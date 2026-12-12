package engine

import (
	"errors"
	"net"
	"os"
	"syscall"

	"github.com/alexus282/ByeByeRKN-Windows/warp"
	"github.com/alexus282/ByeByeRKN-Windows/wintunnel"
)

// Results are local to one search. The window receives a short explanation
// through the existing status field, while the log keeps the underlying error.
type result string

const (
	connected          result = ""
	noHandshake        result = "Серверы WARP не ответили. Проверьте интернет или попробуйте другую сеть."
	invalidEndpoint    result = "Неверный адрес сервера. Проверьте имя и порт от 1 до 65535."
	endpointDNS        result = "DNS не нашёл сервер. Проверьте имя или укажите IP-адрес."
	invalidConfig      result = "Ключи WARP недействительны. Зарегистрируйтесь заново в настройках."
	openFailed         result = "Не удалось запустить VPN-адаптер. Подробности в журнале."
	noAccess           result = "Нет доступа к VPN-адаптеру. Проверьте права службы или запустите portable от администратора."
	missingDLL         result = "Модуль Wintun не найден. Проверьте wintun.dll рядом с программой."
	configureFailed    result = "Windows не настроила VPN-адаптер. Подробности в журнале."
	dnsFailed          result = "Windows не применила DNS для VPN. Проверьте настройки DNS."
	serverRouteFailed  result = "Не удалось настроить маршрут до WARP. Проверьте подключение к сети."
	defaultRouteFailed result = "Windows не добавила маршруты VPN. Проверьте, нет ли другого активного VPN."
	statsFailed        result = "Не удалось прочитать состояние туннеля. Подробности в журнале."
	traceFailed        result = "Сервер ответил, но проверка трафика WARP не прошла. Попробуйте другую сеть."
	outsideWarp        result = "Трафик идёт мимо WARP. Проверьте, нет ли другого активного VPN."
	accountStorage            = "Не удалось сохранить аккаунт WARP. Проверьте место на диске и права записи."
)

// A later timeout (including an MTU retry) must not hide a more specific
// failure or lead to another registration after a successful handshake.
func (r result) prefer(next result) result {
	switch next {
	case noHandshake:
		return r
	case serverRouteFailed, traceFailed:
		if r == outsideWarp || r == traceFailed {
			return r
		}
	}
	return next
}

func endpointFailure(err error) result {
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return endpointDNS
	}
	return invalidEndpoint
}

func openFailure(err error) result {
	switch {
	case errors.Is(err, os.ErrPermission):
		return noAccess
	case errors.Is(err, syscall.ERROR_MOD_NOT_FOUND):
		return missingDLL
	default:
		return openFailed
	}
}

func configureFailure(err error) result {
	if errors.Is(err, wintunnel.ErrDNS) {
		return dnsFailed
	}
	if errors.Is(err, os.ErrPermission) {
		return noAccess
	}
	return configureFailed
}

func registrationMessage(err error) string {
	var api *warp.Error
	var dns *net.DNSError
	var network net.Error
	var file *os.PathError
	switch {
	case errors.As(err, &api) && api.HTTPCode != nil:
		switch code := *api.HTTPCode; {
		case code == 429:
			return "Слишком много регистраций WARP. Повторите попытку позже."
		case code >= 500:
			return "Сервис регистрации WARP временно недоступен. Попробуйте позже."
		default:
			return "WARP отклонил регистрацию устройства. Код ответа в журнале."
		}
	case errors.As(err, &dns):
		return "DNS не нашёл сервис регистрации WARP. Проверьте DNS и интернет."
	case errors.As(err, &network) && network.Timeout():
		return "Сервис регистрации WARP не ответил вовремя. Проверьте интернет."
	case errors.As(err, &network):
		return "Нет связи с сервисом регистрации WARP. Проверьте интернет или смените сеть."
	case errors.As(err, &file):
		return accountStorage
	default:
		return "Не удалось зарегистрировать устройство в WARP. Подробности в журнале."
	}
}
