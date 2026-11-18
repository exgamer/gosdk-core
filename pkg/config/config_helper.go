package config

import (
	"errors"
	"fmt"
	"os"
	"reflect"

	"github.com/spf13/viper"
)

// LoadEnv читает env файлы по порядку + всегда включает OS ENV.
// Первый найденный файл используется.
func LoadEnv(paths ...string) (string, error) {
	viper.Reset()
	viper.SetConfigType("env")

	if len(paths) == 0 {
		paths = []string{
			".env",
		}
	}

	var loadedFrom string

	for _, path := range paths {
		if path == "" {
			continue
		}

		if _, err := os.Stat(path); err != nil {
			if os.IsNotExist(err) {
				continue
			}

			return "", err
		}

		viper.SetConfigFile(path)

		if err := viper.ReadInConfig(); err != nil {
			return "", err
		}

		loadedFrom = path

		break
	}

	// ENV всегда сверху
	viper.AutomaticEnv()

	return loadedFrom, nil
}

// InitConfig Инициализирует конфиг: значения из .env (viper), поверх — из окружения процесса.
// Ключ поля — тег mapstructure, встроенные структуры с ",squash" заполняются рекурсивно; значение из
// окружения разбирается так же, как из .env (int*, uint*, float*, bool, time.Duration, срезы через запятую).
// Ошибка разбора .env и неверное значение из окружения возвращаются (с именем переменной),
// остальные поля при этом заполняются.
func InitConfig[E any](config *E) error {
	var errs []error

	if err := viper.Unmarshal(config); err != nil {
		errs = append(errs, fmt.Errorf("config: env file: %w", err))
	}

	if v := reflect.ValueOf(config).Elem(); v.Kind() == reflect.Struct {
		errs = append(errs, applyOSEnv(v)...)
	}

	return errors.Join(errs...)
}
