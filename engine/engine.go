// Package engine drives the Windows tunnel: it registers a WARP device, scans endpoints with real
// AmneziaWG handshakes, brings the Wintun adapter and its routes up, verifies that traffic really
// leaves through Cloudflare and watches the session for stalls. It follows the Android app's
// VpnController, without MASQUE for now.
package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/alexus282/ByeByeRKN-Windows/awg"
	"github.com/alexus282/ByeByeRKN-Windows/catalog"
	"github.com/alexus282/ByeByeRKN-Windows/probe"
	"github.com/alexus282/ByeByeRKN-Windows/store"
	"github.com/alexus282/ByeByeRKN-Windows/warp"
	"github.com/alexus282/ByeByeRKN-Windows/wintunnel"
)

const (
	// Adapter is both the Wintun adapter name and the netsh interface alias. No spaces: netsh
	// arguments are passed as-is.
	Adapter = "ByeByeRKN"

	scanEndpoints   = 32
	blindAttempts   = 3
	defaultMTU      = 1280
	probeTimeout    = 1500 * time.Millisecond
	monitorEvery    = 5
	monitorGrace    = 30 * time.Second
	firstRetry      = 5 * time.Second
	maxRetry        = 300 * time.Second
	reregisterEvery = 6 * time.Hour
)

// mtuSteps are tried in order when the handshake works but full-size packets get lost on the path.
var mtuSteps = []int{1280, 1200, 1100}

// Core opens the userspace WireGuard device. Tests replace it with a fake, since a real one needs
// administrator rights.
type Core interface {
	Open(name string, mtu int, uapi string) (Session, error)
}

// Session is one running device.
type Session interface {
	Stats() (Stats, error)
	Close()
}

type State int

const (
	Idle State = iota
	Working
	Connected
	Failed
)

// Status is what the window shows. Text is a human-readable stage or error.
type Status struct {
	State    State
	Text     string
	Endpoint string
	Mask     awg.Mask
	RTT      time.Duration
	Since    time.Time
	Verified bool
	Exit     Exit
}

type Traffic struct {
	Rx, Tx int64
}

type Controller struct {
	store *store.Store
	core  Core
	api   *warp.Client
	net   *wintunnel.Tunnel
	trace func(context.Context) (Exit, error)
	scan  func(*probe.Scanner, []string, []awg.Params, func(int, int, int)) []probe.Hit

	mu        sync.Mutex
	status    Status
	traffic   Traffic
	running   bool
	cancel    context.CancelFunc
	done      chan struct{}
	nextNode  chan struct{} // scoped to a single connected session, guarded by mu
	diagnosed bool          // owned by the search loop

	tunnelMu sync.Mutex
	session  Session

	OnStatus  func(Status)
	OnTraffic func(Traffic)
	OnLog     func(string)
}

func New(s *store.Store) *Controller {
	c := &Controller{
		store: s,
		api:   warp.NewClient(),
		net:   wintunnel.New(nil),
		trace: FetchTrace,
		scan:  (*probe.Scanner).Scan,
	}
	c.core = wintunCore{logf: c.logf}
	c.net.Logf = c.logf
	c.api.OnRetry = func(host, mode string) {
		c.logf("WARP API: повторная попытка через %s (%s)", host, mode)
	}
	return c
}

// Connect starts the search in the background. Calling it while already running does nothing.
func (c *Controller) Connect() {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.running = true
	done := make(chan struct{})
	c.done = done
	c.mu.Unlock()

	go func() {
		defer close(done)
		defer func() {
			c.mu.Lock()
			c.running = false
			c.cancel = nil
			c.mu.Unlock()
		}()
		c.loop(ctx)
	}()
}

// Disconnect cancels the search and waits until the routes are removed and the device is closed.
func (c *Controller) Disconnect() {
	c.mu.Lock()
	cancel, done, running := c.cancel, c.done, c.running
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if running && done != nil {
		<-done
	}
}

func (c *Controller) Current() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

func (c *Controller) TrafficNow() Traffic {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.traffic
}

func (c *Controller) Running() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.running
}

var errNextNode = errors.New("next node")

// NextNode wakes the active session loop. It owns teardown and the subsequent
// search, so Disconnect can cancel both without a delayed Connect racing it.
func (c *Controller) NextNode() error {
	if c.store.Settings().ManualEndpoint != "" {
		return errors.New("Для смены узла выберите сервер «Авто».")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.running || c.status.State != Connected || c.nextNode == nil {
		return errors.New("Нет активного подключения.")
	}
	select {
	case c.nextNode <- struct{}{}:
	default:
	}
	return nil
}

// loop retries with growing pauses until the user disconnects, as the Android app does: right after
// a failure WARP can refuse a device for a few seconds and then work.
func (c *Controller) loop(ctx context.Context) {
	defer func() {
		c.closeTunnel()
		c.setTraffic(Traffic{})
		c.setStatus(Status{State: Idle, Text: "Отключено"})
	}()

	retry := firstRetry
	var previous string
	for {
		err := c.connectOnce(ctx, previous == "", previous)
		previous = ""
		if errors.Is(err, errNextNode) && ctx.Err() == nil {
			previous = c.Current().Endpoint
			retry = firstRetry
			c.setStatus(Status{State: Working, Text: "Ищу другой узел…"})
			c.setTraffic(Traffic{})
			continue
		}
		if ctx.Err() != nil {
			return
		}
		c.closeTunnel()
		if err == nil {
			return
		}
		c.logf("не подключилось: %v", err)
		c.setStatus(Status{State: Failed, Text: err.Error()})
		select {
		case <-ctx.Done():
			return
		case <-time.After(retry):
		}
		retry *= 2
		if retry > maxRetry {
			retry = maxRetry
		}
	}
}

// connectOnce climbs the search ladder once: the remembered route, then every disguise over the
// address families that have not answered yet, then a few blind attempts.
func (c *Controller) connectOnce(ctx context.Context, mayReregister bool, previous string) error {
	c.diagnosed = false
	settings := c.store.Settings()
	// Probes must leave through the physical network: a tunnel that carries nothing would swallow
	// them and report "no server answers" about a healthy network.
	c.closeTunnel()
	var manualAddress string
	if settings.ManualEndpoint != "" {
		// A scan skips unresolvable addresses. Report bad input before
		// registering a device or discarding a remembered route.
		endpoint, err := ResolveEndpoint(ctx, settings.ManualEndpoint)
		if err != nil {
			c.logf("%v", err)
			return errors.New(string(endpointFailure(err)))
		}
		manualAddress = endpoint
	}
	account, err := c.ensureAccount(settings)
	if err != nil {
		c.logf("%v", err)
		return errors.New(registrationMessage(err))
	}

	scanner, err := c.newScanner(account)
	if err != nil {
		c.logf("конфигурация: %v", err)
		return errors.New(string(invalidConfig))
	}

	reason := noHandshake
	finish := func(outcome result) (done bool, err error) {
		if ctx.Err() != nil {
			return true, nil
		}
		switch outcome {
		case connected:
			return true, c.serve(ctx)
		case openFailed, noAccess, missingDLL, invalidConfig, configureFailed, dnsFailed, defaultRouteFailed, statsFailed:
			// Trying every server cannot fix a local adapter failure.
			return true, errors.New(string(outcome))
		default:
			reason = reason.prefer(outcome)
			return false, nil
		}
	}

	last := c.store.LastGood()
	var lastRetry []int
	if settings.ManualEndpoint != "" {
		previous = ""
	}
	if previous == "" && last != nil && last.Matches(settings) {
		c.setStatus(Status{State: Working, Text: "Проверяю последний удачный сервер…"})
		if c.answers(ctx, account, *last) {
			// Start with the MTU that worked. In automatic mode, move on to
			// other hosts before spending more attempts on a stale route.
			steps := mtuOrder(last.MTU)
			if settings.ManualEndpoint == "" {
				lastRetry = steps[1:]
				steps = steps[:1]
			}
			outcome := c.tryMTUs(ctx, account, settings, *last, steps, false)
			if outcome != traceFailed {
				lastRetry = nil
			}
			if done, err := finish(outcome); done {
				return err
			}
		} else {
			c.logf("последний сервер %s больше не отвечает", last.Endpoint)
			if err := c.store.ForgetServer(); err != nil {
				c.logf("не сохранил настройки: %v", err)
			}
		}
	}

	endpoints := probe.Sample(scanEndpoints)
	if settings.ManualEndpoint != "" {
		endpoints = []string{settings.ManualEndpoint}
		scanner.Resolve = func(string) (*net.UDPAddr, error) { return net.ResolveUDPAddr("udp", manualAddress) }
	}
	masks := awg.AutoOrder
	if settings.Obfuscation != "" {
		mask, ok := awg.ParseMask(settings.Obfuscation)
		if !ok {
			return fmt.Errorf("неизвестная обфускация %q", settings.Obfuscation)
		}
		masks = []awg.Mask{mask}
	}

	// On an explicit switch, only try different hosts. Keep the known
	// working route until a replacement has actually passed verification.
	if previous != "" {
		endpoints = otherHosts(endpoints, previous)
	}
	reached := make(map[string]bool)
	for _, mask := range masks {
		if ctx.Err() != nil {
			return nil
		}
		var remaining []string
		for _, endpoint := range endpoints {
			if !reached[catalog.FamilyOf(endpoint)] {
				remaining = append(remaining, endpoint)
			}
		}
		if len(remaining) == 0 {
			break
		}
		params := awg.NewParams(mask, settings.QuicSNI)
		hits := c.scan(scanner, remaining, []awg.Params{params}, func(done, total, found int) {
			c.setStatus(Status{State: Working, Text: fmt.Sprintf("Сканирую %s: %d/%d, ответили %d", mask, done, total, found)})
		})
		if len(hits) == 0 {
			continue
		}
		for _, hit := range hits {
			reached[catalog.FamilyOf(hit.Endpoint)] = true
		}
		routes := orderedRoutes(hits, previous)
		if done, err := finish(c.tryRoutes(ctx, account, settings, routes, previous != "")); done {
			return err
		}
		if previous != "" {
			break
		}
	}

	if previous != "" {
		if last != nil && last.Endpoint == previous && last.Matches(settings) {
			c.logf("Другой узел не найден. Возвращаюсь к прежнему.")
			if done, err := finish(c.try(ctx, account, settings, *last)); done {
				return err
			}
		}
	} else if len(reached) == 0 && settings.ManualEndpoint == "" {
		// Probes may be filtered while the tunnel itself works: try a few blindly.
		c.setStatus(Status{State: Working, Text: "Пробую подключиться вслепую…"})
		var routes []store.Candidate
		for _, endpoint := range probe.Sample(blindAttempts) {
			routes = append(routes, store.Candidate{Endpoint: endpoint, Params: awg.NewParams(awg.QUIC, settings.QuicSNI), MTU: defaultMTU})
		}
		if done, err := finish(c.tryRoutes(ctx, account, settings, routes, false)); done {
			return err
		}
	}

	if len(lastRetry) > 0 && ctx.Err() == nil {
		if done, err := finish(c.tryMTUs(ctx, account, settings, *last, lastRetry, false)); done {
			return err
		}
	}

	// Handshakes that fail everywhere can mean Cloudflare no longer accepts this key.
	if ctx.Err() != nil {
		return nil
	}
	if reason == noHandshake && settings.ManualEndpoint != "" {
		return errors.New("Сервер не ответил. Проверьте адрес и порт или выберите «Авто».")
	}
	if reason == noHandshake && mayReregister && time.Since(c.store.LastRegisterAt()) > reregisterEvery {
		c.logf("ни один сервер не ответил на handshake: регистрирую новое устройство")
		if err := c.store.ResetAccount(); err != nil {
			c.logf("не сохранил настройки: %v", err)
			return errors.New(accountStorage)
		}
		return c.connectOnce(ctx, false, "")
	}
	return errors.New(string(reason))
}

// try connects through one route, falling back to a smaller MTU when the handshake works but
// traffic does not. On success it leaves the tunnel up and remembers the route.
func (c *Controller) try(ctx context.Context, account *warp.WarpAccount, settings store.Settings, candidate store.Candidate) result {
	return c.tryMTUs(ctx, account, settings, candidate, mtuOrder(candidate.MTU), false)
}

func mtuOrder(first int) []int {
	if first == 0 {
		first = defaultMTU
	}
	steps := []int{first}
	for _, mtu := range mtuSteps {
		if mtu != first {
			steps = append(steps, mtu)
		}
	}
	return steps
}

func (c *Controller) tryMTUs(ctx context.Context, account *warp.WarpAccount, settings store.Settings, candidate store.Candidate, steps []int, quick bool) result {
	reason := noHandshake
	for i, mtu := range steps {
		if ctx.Err() != nil {
			return reason
		}
		route := candidate
		route.MTU = mtu
		text := fmt.Sprintf("Подключаюсь: %s · %s", route.Endpoint, route.Params.Mask)
		if i > 0 || mtu != defaultMTU {
			text += fmt.Sprintf(" · MTU %d", mtu)
		}
		c.setStatus(Status{State: Working, Text: text})

		outcome := c.establish(ctx, account, settings, route, quick)
		switch outcome {
		case connected:
			if err := c.store.SetLastGood(&route); err != nil {
				c.logf("не сохранил удачный маршрут: %v", err)
			}
			return outcome
		case traceFailed:
			reason = reason.prefer(outcome)
		default:
			// A smaller MTU cannot repair a missing handshake or a bypassed tunnel.
			return reason.prefer(outcome)
		}
	}
	return reason
}

// establish brings one route up. The first request through the fresh tunnel is deliberate:
// WireGuard starts a handshake only when the OS sends something into the tunnel, so it both forces
// the handshake and proves that traffic really goes through WARP.
func (c *Controller) establish(ctx context.Context, account *warp.WarpAccount, settings store.Settings, candidate store.Candidate, quick bool) result {
	endpoint, err := ResolveEndpoint(ctx, candidate.Endpoint)
	if err != nil {
		c.logf("%v", err)
		return endpointFailure(err)
	}
	uapi, err := RenderUAPI(account.PrivateKey, account.PeerPublicKey, endpoint, candidate.Params)
	if err != nil {
		c.logf("конфигурация: %v", err)
		return invalidConfig
	}

	c.tunnelMu.Lock()
	defer c.tunnelMu.Unlock()
	// Remove routes and DNS while the interface alias still resolves. Closing Wintun first makes
	// netsh fail, and Windows can then reuse the interface index with stale tunnel routes.
	c.net.Teardown()
	c.closeSessionLocked()

	session, err := c.core.Open(Adapter, candidate.MTU, uapi)
	if err != nil {
		c.logf("не удалось создать адаптер: %v", err)
		return openFailure(err)
	}
	c.session = session
	up := false
	defer func() {
		if !up {
			c.net.Teardown()
			c.closeSessionLocked()
		}
	}()

	if err := c.net.Configure(Adapter, account.AddressV4, account.AddressV6, candidate.MTU, store.DNSServers(settings.DNS)); err != nil {
		c.logf("настройка адаптера: %v", err)
		return configureFailure(err)
	}
	if err := c.net.PinEndpoint(Adapter, endpoint); err != nil {
		c.logf("маршрут до сервера: %v", err)
		return serverRouteFailed
	}
	if err := c.net.DefaultRoute(Adapter); err != nil {
		c.logf("основной маршрут: %v", err)
		return defaultRouteFailed
	}

	checkCtx := ctx
	if quick {
		var cancel context.CancelFunc
		checkCtx, cancel = context.WithTimeout(ctx, quickTraceTimeout)
		defer cancel()
	}
	exit, traceErr := c.trace(checkCtx)
	if ctx.Err() != nil {
		return noHandshake
	}
	stats, statsErr := session.Stats()
	if statsErr != nil {
		c.logf("статистика туннеля: %v", statsErr)
		return statsFailed
	}
	if stats.Handshake.IsZero() {
		if traceErr != nil {
			c.logf("%s · %s · MTU %d: handshake не прошёл: %v", candidate.Endpoint, candidate.Params.Mask, candidate.MTU, traceErr)
		} else {
			c.logf("Сервер не подтвердил соединение.")
		}
		return noHandshake
	}
	if traceErr != nil {
		c.logf("%s · %s · MTU %d · rx=%d tx=%d: проверка WARP не прошла: %v", candidate.Endpoint, candidate.Params.Mask, candidate.MTU, stats.Rx, stats.Tx, traceErr)
		// A full Windows route dump launches PowerShell. Collect it at most
		// once on the slower pass instead of blocking every alternative.
		if !quick && !c.diagnosed {
			c.diagnosed = true
			c.logf("Диагностика Windows: %s", c.net.Diagnose(Adapter, "1.1.1.1"))
		}
		return traceFailed
	}
	if !exit.Warp {
		c.logf("handshake есть, но trace показывает warp=off: трафик идёт мимо туннеля")
		return outsideWarp
	}

	// Traffic leaving through WARP is the whole proof. Extra probes only delay the connection and
	// cannot predict how an app will behave through an approximate exit.
	c.logf("подключено: %s · %s, выход %s (%s)", candidate.Endpoint, candidate.Params.Mask, exit.Colo, exit.Country)
	c.setStatus(Status{
		State: Connected, Text: "Подключено", Endpoint: candidate.Endpoint, Mask: candidate.Params.Mask,
		RTT: time.Duration(candidate.RTTMs) * time.Millisecond, Since: time.Now(), Verified: true,
		Exit: exit,
	})
	up = true
	return connected
}

// serve watches a connected session until it is cancelled or looks dead. Counters only raise a
// suspicion; a real request through the tunnel decides, to avoid flapping on an idle machine.
func (c *Controller) serve(ctx context.Context) error {
	c.mu.Lock()
	nextNode := c.nextNode
	c.mu.Unlock()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	detector := &stallDetector{}
	quietUntil := time.Now().Add(monitorGrace)
	ticks := 0

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-nextNode:
			return errNextNode
		case <-ticker.C:
			stats, err := c.stats()
			if err != nil {
				c.logf("статистика туннеля: %v", err)
				return errors.New(string(statsFailed))
			}
			c.setTraffic(Traffic{Rx: stats.Rx, Tx: stats.Tx})
			ticks++
			if ticks%monitorEvery != 0 {
				continue
			}
			now := time.Now()
			reason := detector.update(now, stats.Rx, stats.Tx, stats.Handshake)
			if reason == "" || now.Before(quietUntil) {
				continue
			}
			c.logf("соединение подозрительно: %s", reason)
			if exit, err := c.trace(ctx); err == nil && exit.Warp {
				detector.reset()
				quietUntil = now.Add(monitorGrace)
				continue
			}
			return errors.New("Туннель перестал передавать данные. Проверьте подключение к интернету.")
		}
	}
}

func (c *Controller) stats() (Stats, error) {
	c.tunnelMu.Lock()
	defer c.tunnelMu.Unlock()
	if c.session == nil {
		return Stats{}, errors.New("туннель не запущен")
	}
	return c.session.Stats()
}

func (c *Controller) closeTunnel() {
	c.tunnelMu.Lock()
	c.net.Teardown()
	c.closeSessionLocked()
	c.tunnelMu.Unlock()
}

func (c *Controller) closeSessionLocked() {
	if c.session != nil {
		c.session.Close()
		c.session = nil
	}
}

func (c *Controller) ensureAccount(settings store.Settings) (*warp.WarpAccount, error) {
	if account := c.store.Account(); account != nil {
		return account, nil
	}
	c.setStatus(Status{State: Working, Text: "Регистрирую устройство в WARP…"})
	account, err := c.api.Register()
	if err != nil {
		return nil, fmt.Errorf("регистрация WARP: %w", err)
	}
	if err := c.store.SetAccount(account); err != nil {
		return nil, err
	}
	if err := c.store.SetLastRegisterAt(time.Now()); err != nil {
		c.logf("не сохранил время регистрации: %v", err)
	}
	// A fresh device starts as free WARP: the stored WARP+ key, if any, goes on it too.
	if settings.WarpPlusKey != "" {
		if _, err := c.api.ApplyLicense(account, settings.WarpPlusKey); err != nil {
			c.logf("WARP+ ключ не привязан: %v", err)
		}
	}
	return account, nil
}

// ApplyWarpPlus binds a WARP+ key and remembers it for later registrations.
func (c *Controller) ApplyWarpPlus(key string) (string, error) {
	license := strings.TrimSpace(key)
	if !warp.IsLicense(license) {
		return "", errors.New("ключ должен выглядеть как xxxxxxxx-xxxxxxxx-xxxxxxxx")
	}
	settings := c.store.Settings()
	account, err := c.ensureAccount(settings)
	if err != nil {
		return "", err
	}
	plus, err := c.api.ApplyLicense(account, license)
	if err != nil {
		return "", err
	}
	settings.WarpPlusKey = license
	if err := c.store.SetSettings(settings); err != nil {
		return "", err
	}
	if plus.WarpPlus {
		return "WARP+ активирован", nil
	}
	return "Ключ принят: " + plus.AccountType, nil
}

// ExportConfig is the session as a wg-quick config, for import into another AmneziaWG client.
func (c *Controller) ExportConfig() (string, error) {
	account := c.store.Account()
	if account == nil {
		return "", errors.New("аккаунт WARP ещё не создан: подключитесь один раз")
	}
	settings := c.store.Settings()
	candidate := store.Candidate{Endpoint: "162.159.192.1:2408", Params: awg.NewParams(awg.QUIC, settings.QuicSNI), MTU: defaultMTU}
	if settings.ManualEndpoint != "" {
		candidate.Endpoint = settings.ManualEndpoint
	}
	if mask, ok := awg.ParseMask(settings.Obfuscation); ok {
		candidate.Params = awg.NewParams(mask, settings.QuicSNI)
	}
	if last := c.store.LastGood(); last != nil && last.Matches(settings) {
		candidate = *last
	}
	if candidate.MTU == 0 {
		candidate.MTU = defaultMTU
	}
	return RenderConfig(account, candidate.Endpoint, candidate.Params, store.DNSServers(settings.DNS), candidate.MTU), nil
}

func (c *Controller) newScanner(account *warp.WarpAccount) (*probe.Scanner, error) {
	p, err := probe.NewFromBase64(account.PrivateKey, account.PeerPublicKey, nil)
	if err != nil {
		return nil, err
	}
	scanner := probe.NewScanner(p)
	scanner.Timeout = probeTimeout
	return scanner, nil
}

func (c *Controller) answers(ctx context.Context, account *warp.WarpAccount, candidate store.Candidate) bool {
	p, err := probe.NewFromBase64(account.PrivateKey, account.PeerPublicKey, nil)
	if err != nil {
		c.logf("probe: %v", err)
		return false
	}
	endpoint, err := ResolveEndpoint(ctx, candidate.Endpoint)
	if err != nil {
		return false
	}
	address, err := net.ResolveUDPAddr("udp", endpoint)
	if err != nil {
		return false
	}
	_, err = p.Probe(address, candidate.Params, probeTimeout)
	return err == nil
}

func (c *Controller) setStatus(status Status) {
	c.mu.Lock()
	c.status = status
	if status.State == Connected {
		c.nextNode = make(chan struct{}, 1)
	} else {
		c.nextNode = nil
	}
	callback := c.OnStatus
	c.mu.Unlock()
	if callback != nil {
		callback(status)
	}
}

func (c *Controller) setTraffic(traffic Traffic) {
	c.mu.Lock()
	c.traffic = traffic
	callback := c.OnTraffic
	c.mu.Unlock()
	if callback != nil {
		callback(traffic)
	}
}

func (c *Controller) logf(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	c.mu.Lock()
	callback := c.OnLog
	c.mu.Unlock()
	if callback != nil {
		callback(line)
	}
}
