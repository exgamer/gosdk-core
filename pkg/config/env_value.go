package config

import (
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"
)

var (
	durationType         = reflect.TypeFor[time.Duration]()
	errUnsupportedFloats = errors.New("NaN and Inf are not supported")
)

// applyOSEnv Заполняет поля структуры v значениями из окружения процесса.
// Ключ — имя из тега mapstructure (как у viper для .env); поля встроенных структур с опцией ",squash"
// обходятся рекурсивно. Неверное значение — ошибка с именем переменной, остальные поля при этом заполняются.
func applyOSEnv(v reflect.Value) []error {
	var errs []error

	t := v.Type()

	for i := range t.NumField() {
		field := t.Field(i)

		name, opts, _ := strings.Cut(field.Tag.Get("mapstructure"), ",")
		if name == "-" {
			continue
		}

		// встроенная структура неэкспортируемого типа: её экспортируемые поля заполняются, как у viper
		if !field.IsExported() && !field.Anonymous {
			continue
		}

		fv := v.Field(i)

		if hasOption(opts, "squash") {
			errs = append(errs, applySquashed(fv)...)

			continue
		}

		if name == "" || !field.IsExported() {
			continue
		}

		value, exists := os.LookupEnv(name)
		if !exists {
			continue
		}

		if err := setFromEnv(fv, value); err != nil {
			errs = append(errs, fmt.Errorf("config: env %s: invalid %s value: %w", name, fieldKind(fv.Type()), err))
		}
	}

	return errs
}

// applySquashed Встроенная структура (",squash"): значением или указателем; nil-указатель создаётся.
func applySquashed(fv reflect.Value) []error {
	switch {
	case fv.Kind() == reflect.Struct:
		return applyOSEnv(fv)
	case fv.Kind() == reflect.Pointer && fv.Type().Elem().Kind() == reflect.Struct:
		if fv.IsNil() {
			if !fv.CanSet() {
				return nil
			}

			fv.Set(reflect.New(fv.Type().Elem()))
		}

		return applyOSEnv(fv.Elem())
	default:
		return nil
	}
}

func fieldKind(t reflect.Type) reflect.Kind {
	if t.Kind() == reflect.Pointer {
		return t.Elem().Kind()
	}

	return t.Kind()
}

// setFromEnv Приводит строку из окружения к типу поля по правилам viper для .env:
// time.Duration — time.ParseDuration, срезы — через запятую, int*/uint*/float*/bool — strconv
// (пустая строка — нулевое значение, целые — с префиксами 0x/0o/0b); тип со своим UnmarshalJSON
// получает строку JSON, с UnmarshalText — строку как есть.
func setFromEnv(fv reflect.Value, value string) error {
	if fv.Kind() == reflect.Pointer {
		target := reflect.New(fv.Type().Elem())
		if err := setFromEnv(target.Elem(), value); err != nil {
			return err
		}

		fv.Set(target)

		return nil
	}

	if handled, err := unmarshalOwn(fv, value); handled {
		return err
	}

	if fv.Type() == durationType {
		return setDuration(fv, value)
	}

	switch fv.Kind() {
	case reflect.String:
		fv.SetString(value)

		return nil
	case reflect.Interface:
		if fv.NumMethod() != 0 {
			return fmt.Errorf("unsupported type %s", fv.Type())
		}

		fv.Set(reflect.ValueOf(value))

		return nil
	case reflect.Slice:
		return setSlice(fv, value)
	default:
		return setScalar(fv, value)
	}
}

// unmarshalOwn Тип со своим UnmarshalJSON (приоритет, как у encoding/json) или UnmarshalText.
func unmarshalOwn(fv reflect.Value, value string) (bool, error) {
	if !fv.CanAddr() {
		return false, nil
	}

	switch u := fv.Addr().Interface().(type) {
	case json.Unmarshaler:
		data, err := json.Marshal(value)
		if err != nil {
			return true, err
		}

		return true, u.UnmarshalJSON(data)
	case encoding.TextUnmarshaler:
		return true, u.UnmarshalText([]byte(value))
	default:
		return false, nil
	}
}

// setDuration Как StringToTimeDurationHookFunc у viper; пустая строка — 0.
func setDuration(fv reflect.Value, value string) error {
	if value == "" {
		fv.SetInt(0)

		return nil
	}

	d, err := time.ParseDuration(value)
	if err != nil {
		return err
	}

	fv.SetInt(int64(d))

	return nil
}

// setSlice Значения через запятую, как StringToSliceHookFunc(",") у viper; пустая строка — пустой срез.
func setSlice(fv reflect.Value, value string) error {
	parts := []string{}
	if value != "" {
		parts = strings.Split(value, ",")
	}

	out := reflect.MakeSlice(fv.Type(), len(parts), len(parts))
	for i, part := range parts {
		if err := setFromEnv(out.Index(i), part); err != nil {
			return fmt.Errorf("element %d: %w", i, err)
		}
	}

	fv.Set(out)

	return nil
}

func setScalar(fv reflect.Value, value string) error {
	if !isScalarKind(fv.Kind()) {
		return fmt.Errorf("unsupported type %s", fv.Type())
	}

	typed, err := parseScalar(fv.Type(), value)
	if err != nil {
		return err
	}

	fv.Set(reflect.ValueOf(typed).Convert(fv.Type()))

	return nil
}

func hasOption(opts, want string) bool {
	for opt := range strings.SplitSeq(opts, ",") {
		if strings.TrimSpace(opt) == want {
			return true
		}
	}

	return false
}

func isScalarKind(kind reflect.Kind) bool {
	switch kind {
	case reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	default:
		return false
	}
}

// parseScalar Разбирает строку как mapstructure с WeaklyTypedInput (так viper читает .env):
// пустая строка — нулевое значение, целые — с префиксами 0x/0o/0b.
func parseScalar(t reflect.Type, value string) (any, error) {
	if value == "" && t.Kind() == reflect.Bool {
		return false, nil
	}

	if value == "" {
		value = "0"
	}

	switch t.Kind() {
	case reflect.Bool:
		return strconv.ParseBool(value)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.ParseInt(value, 0, t.Bits())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.ParseUint(value, 0, t.Bits())
	default:
		return parseFloat(value, t.Bits())
	}
}

// parseFloat NaN и Inf в конфиге — ошибка значения.
func parseFloat(value string, bitSize int) (any, error) {
	f, err := strconv.ParseFloat(value, bitSize)
	if err != nil {
		return nil, err
	}

	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, errUnsupportedFloats
	}

	return f, nil
}
