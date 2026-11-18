# Application Core — Usage Guide

Данный документ описывает, как использовать `App` и модульную архитектуру  
(инициализация, регистрация модулей, запуск, graceful shutdown).

---

## 🧠 Концепция

### App

`App` — это корень приложения.  
Он отвечает за:
- инициализацию конфигурации
- создание DI контейнера
- регистрацию и запуск ядер
- регистрацию и запуск бизнес модулей
- корректное завершение работы

---

## 🧱 Ядра приложения (Kernel)

Ядро — это логический модуль приложения для расширения программы (HTTP, Брокеры сообщений, работа с БД и тп)

## Интерфейс ядра

```go
type KernelInterface interface {
    Name() string
    Register(app *App) error
    Start(app *App) error
    Stop(ctx context.Context) error
}
```

---

## 🧱 Модули приложения

Модуль — это логический бизнес-блок:
- регистрирует свои зависимости
- подключает роуты / обработчики
- не управляет lifecycle сервиса напрямую

### Интерфейс модуля

```go
type ModuleInterface interface {
    Name() string
	Init(app *App) error
}
```

> ❗ `Name()` **должен быть статическим** и уникальным

---

### Пример модуля

```go
type CommonModule struct{}

func (CommonModule) Name() string {
    return "common"
}

func (m CommonModule) Register(app *app.App) error {
    di.Register(app.Container, &ClockService{})
	
    return nil
}
```

---

## Жизненный цикл приложения

1. Создание `App`
2. Регистрация и инициализация ядер (`RegisterAndInitKernels`) — `Init` по очереди в порядке регистрации:
   ядро может опираться на то, что положили в контейнер ядра перед ним
3. Запуск ядер (`RunAll`) — `Start` по очереди в порядке регистрации, первая ошибка останавливает запуск
   следующих; ядро, чей `Start` блокирует до конца работы (`ConsoleKernel`), регистрируйте последним
4. Регистрация и инициализация бизнес модулей (`RegisterAndInitModules`)
5. Ожидание завершения (`WaitForShutdown`) — по `SIGINT`/`SIGTERM`, `Fail(err)` или отмене контекста

### Остановка

- stop hooks (`AddStopHook`, `Stop` ядер) вызываются в обратном порядке: ядра — в обратном порядке запуска;
  хук, добавленный до инициализации приложения, тоже вызывается;
- у hooks общий бюджет 20 с (их `ctx`), у закрытия зависимостей контейнера — свой (4 с) после hooks;
- паника в hook — ошибка этого hook, остальные выполняются;
- жёсткий предел всей остановки — 25 с: hook, который не уважает `ctx`, не держит процесс дольше —
  `WaitForShutdown` возвращает `ErrShutdownDeadline`;
- если остановку начал сигнал, следующий сигнал завершает процесс сразу (`exit 1`); после `Fail` первый
  `SIGTERM` (оркестратор) остановку не обрывает, принудительный выход — по второму.

`WaitForShutdown` возвращает ошибку: причину аварийной остановки (ошибку из `Fail`, ошибку инициализации)
и ошибки остановки (ошибка или паника hook, `ErrShutdownDeadline`); штатная остановка по сигналу — `nil`.
Фатальная ошибка всегда пишется в лог. Процесс с ошибкой завершайте с ненулевым кодом — иначе
оркестратор считает аварию штатным выходом.

---

## Пример main.go

```go
func main() {
    appInstance := app.NewApp()

    if err := appInstance.RegisterAndInitKernels(
        &http.HttpKernel{},
    ); err != nil {
        log.Fatal(err)
    }

    if err := appInstance.RegisterAndInitModules(
        &CommonModule{},
    ); err != nil {
        log.Fatal(err)
    }

    if err := appInstance.RunAll(); err != nil {
        log.Fatal(err)
    }

    if err := appInstance.WaitForShutdown(); err != nil {
        log.Printf("application stopped with error: %v", err)
        os.Exit(1)
    }
}
```

Вызов `appInstance.WaitForShutdown()` отдельной инструкцией (без проверки ошибки) по-прежнему компилируется,
но процесс тогда завершится с кодом 0 и после `Fail`.

---

## 🧩 Dependency Injection (pkg/di)

Контейнер поддерживает:
- singleton зависимости
- фабрики (lazy)
- автоматическое разрешение зависимостей по типу

[Примеры работы с DI](../di/README.MD)

## Итог

Архитектура обеспечивает предсказуемый lifecycle, корректный graceful shutdown  
и готовность к Docker / Kubernetes.
