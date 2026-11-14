package config

import (
	"fmt"
	"log/slog"
)

// secretMask То, что печатается вместо значения секрета.
const secretMask = "***"

// Secret Строка-секрет в конфиге (пароль, токен, ключ). Заполняется InitConfig из окружения как обычная строка;
// при печати (fmt, %v/%+v/%#v/%s/%q, String, json, slog) выводится «***». Настоящее значение — Value().
type Secret string

// Value Настоящее значение секрета — передавать только туда, где оно нужно (DSN, заголовок авторизации).
func (s Secret) Value() string {
	return string(s)
}

// String Маска вместо значения.
func (s Secret) String() string {
	return secretMask
}

// GoString Маска вместо значения для %#v.
func (s Secret) GoString() string {
	return `"` + secretMask + `"`
}

// Format Маска для любого глагола fmt.
func (s Secret) Format(f fmt.State, verb rune) {
	switch verb {
	case 'q':
		_, _ = fmt.Fprintf(f, "%q", secretMask)
	case 'v':
		if f.Flag('#') {
			_, _ = fmt.Fprint(f, s.GoString())

			return
		}

		_, _ = fmt.Fprint(f, secretMask)
	default:
		_, _ = fmt.Fprint(f, secretMask)
	}
}

// MarshalJSON Маска в JSON (дамп конфига, лог структурой).
func (s Secret) MarshalJSON() ([]byte, error) {
	return []byte(`"` + secretMask + `"`), nil
}

// LogValue Маска в slog.
func (s Secret) LogValue() slog.Value {
	return slog.StringValue(secretMask)
}
