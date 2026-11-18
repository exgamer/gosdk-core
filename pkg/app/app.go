package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/exgamer/gosdk-core/pkg/config"
	coreContext "github.com/exgamer/gosdk-core/pkg/context"
	"github.com/exgamer/gosdk-core/pkg/di"
	"github.com/exgamer/gosdk-core/pkg/logger"
)

const (
	// stopHooksTimeout Бюджет stop hooks (Stop kernel'ов и хуки приложения) — их ctx.
	stopHooksTimeout = 20 * time.Second
	// containerCloseTimeout Свой бюджет закрытия зависимостей контейнера после stop hooks.
	containerCloseTimeout = 4 * time.Second
	// shutdownDeadline Жёсткий предел всей остановки (меньше 30 с terminationGracePeriod по умолчанию).
	shutdownDeadline = 25 * time.Second
)

// ErrShutdownDeadline Остановка не уложилась в shutdownDeadline: какой-то stop hook не вернулся.
var ErrShutdownDeadline = errors.New("shutdown deadline exceeded")

// exitFunc Выход процесса при принудительной остановке (подменяется в тестах).
var exitFunc = os.Exit

func NewApp() *App {
	return &App{}
}

type App struct {
	BaseConfig *config.BaseConfig
	Location   *time.Location
	Container  *di.Container

	EnvFilePaths []string

	KernelManager *KernelManager
	ModuleManager *ModuleManager

	stopHooks       []func(ctx context.Context) error
	shutdownTimeout time.Duration
	once            sync.Once
	shutdownOnce    sync.Once
	mu              sync.Mutex
	initErr         error
	shutdownErr     error
	// stopDeadline, closeTimeout — константы shutdownDeadline и containerCloseTimeout (в тестах — короче)
	stopDeadline time.Duration
	closeTimeout time.Duration

	ctx    context.Context
	cancel context.CancelFunc
	errCh  chan error
}

func (app *App) GetContext() context.Context {
	return app.ctx
}

func (app *App) RegisterAndInitModules(m ...ModuleInterface) error {
	if err := app.RegisterModules(m...); err != nil {
		return err
	}

	if err := app.InitModules(); err != nil {
		return err
	}

	return nil
}

func (app *App) RegisterModules(m ...ModuleInterface) error {
	if err := app.ensureInit(); err != nil {
		return err
	}

	return app.ModuleManager.RegisterAll(m...)
}

// RegisterModule регистрирует модуль
func (app *App) RegisterModule(m ModuleInterface) error {
	if err := app.ensureInit(); err != nil {
		return err
	}

	return app.ModuleManager.Register(m)
}

func (app *App) InitModules() error {
	if err := app.ensureInit(); err != nil {
		return err
	}

	return app.ModuleManager.InitAll(app)
}

// InitModule выполняет init модуля (один раз)
func (app *App) InitModule(name string) error {
	if err := app.ensureInit(); err != nil {
		return err
	}

	return app.ModuleManager.Init(app, name)
}

func (app *App) RegisterAndInitKernels(k ...KernelInterface) error {
	if err := app.RegisterKernels(k...); err != nil {
		return err
	}

	if err := app.InitKernels(); err != nil {
		return err
	}

	return nil
}

func (app *App) RegisterKernels(k ...KernelInterface) error {
	if err := app.ensureInit(); err != nil {
		return err
	}

	return app.KernelManager.RegisterAll(k...)
}

// RegisterKernel регистрирует kernel
func (app *App) RegisterKernel(k KernelInterface) error {
	if err := app.ensureInit(); err != nil {
		return err
	}

	return app.KernelManager.Register(k)
}

func (app *App) InitKernels() error {
	if err := app.ensureInit(); err != nil {
		return err
	}

	return app.KernelManager.InitAll(app)
}

// InitKernel выполняет init kernel (один раз)
func (app *App) InitKernel(name string) error {
	if err := app.ensureInit(); err != nil {
		return err
	}

	return app.KernelManager.Init(app, name)
}

func (app *App) RunAll() error {
	if err := app.ensureInit(); err != nil {
		return err
	}

	return app.KernelManager.RunAll(app)
}

// RunKernel запускает kernel
func (app *App) RunKernel(name string) error {
	if err := app.ensureInit(); err != nil {
		return err
	}

	return app.KernelManager.Run(app, name)
}

// ensureInit гарантирует initApp 1 раз и возвращает ошибку инициализации.
func (app *App) ensureInit() error {
	app.once.Do(func() {
		app.initErr = app.initApp()
	})

	return app.initErr
}

// initApp инициализация приложения
func (app *App) initApp() error {
	app.shutdownTimeout = stopHooksTimeout

	if app.errCh == nil {
		app.errCh = make(chan error, 1)
	}

	if app.ctx == nil || app.cancel == nil {
		app.ctx, app.cancel = context.WithCancel(context.Background())
	}

	// Container
	if app.Container == nil {
		app.Container = di.NewContainer()
	}

	// KernelManager
	if app.KernelManager == nil {
		app.KernelManager = NewKernelManager()
	}

	// ModuleManager
	if app.ModuleManager == nil {
		app.ModuleManager = NewModuleManager()
	}

	// Config
	{
		loadedFrom, err := config.LoadEnv(app.EnvFilePaths...)

		if err != nil {
			return err
		}

		if loadedFrom != "" {
			log.Println("env loaded from: " + loadedFrom)
		} else {
			log.Println("env loaded from OS ENV only")
		}

		baseConfig := &config.BaseConfig{}
		if err := config.InitConfig(baseConfig); err != nil {
			return err
		}

		app.BaseConfig = baseConfig
		logger.SetLevel(logger.ParseLevel(baseConfig.LogLevel))
		logger.Dump(app.ctx, baseConfig)

		appInfo := config.GetInstanceAppInfo(baseConfig)

		app.ctx = coreContext.WithAppInfo(app.ctx, appInfo)
		di.Register(app.Container, app.BaseConfig)
	}

	// Timezone
	{
		if app.BaseConfig != nil && app.BaseConfig.TimeZone != "" {
			location, err := time.LoadLocation(app.BaseConfig.TimeZone)
			if err != nil {
				return err
			}
			app.Location = location
			di.Register(app.Container, app.Location)
		}
	}

	return nil
}

// AddStopHook Добавить функцию, которая будет вызвана на shutdown (в обратном порядке добавления).
// Хук, добавленный до инициализации приложения, тоже вызывается.
func (app *App) AddStopHook(hook func(ctx context.Context) error) {
	if hook == nil {
		return
	}

	app.mu.Lock()
	app.stopHooks = append(app.stopHooks, hook)
	app.mu.Unlock()
}

// WaitForShutdown Ждёт SIGINT/SIGTERM, Fail или отмену контекста приложения и останавливает приложение:
// stop hooks в обратном порядке (Stop kernel'ов — в обратном порядке запуска), затем зависимости контейнера.
// Возвращает причину аварийной остановки (ошибку из Fail или ошибку инициализации) вместе с ошибками
// остановки (ошибка или паника hook'а, ErrShutdownDeadline); штатная остановка по сигналу — nil.
// Вызывающий код завершает процесс с ненулевым кодом при ошибке:
//
//	if err := appInstance.WaitForShutdown(); err != nil {
//	    log.Printf("application stopped with error: %v", err)
//	    os.Exit(1)
//	}
func (app *App) WaitForShutdown() error {
	app.shutdownOnce.Do(func() {
		app.shutdownErr = app.waitForShutdown()
	})

	return app.shutdownErr
}

func (app *App) waitForShutdown() error {
	if err := app.ensureInit(); err != nil {
		log.Printf("Shutting down application (init error): %v", err)

		return errors.Join(err, app.stop())
	}

	stop := make(chan os.Signal, 2)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(stop)

	var fatal error

	bySignal := false

	select {
	case <-stop:
		bySignal = true
	case fatal = <-app.errCh:
	case <-app.ctx.Done():
		// Fail кладёт ошибку до отмены контекста: select мог выбрать эту ветку раньше errCh
		fatal = app.takeFatal()
	}

	switch {
	case fatal != nil:
		log.Printf("Shutting down application (fatal error): %v", fatal)
	case bySignal:
		log.Println("Shutting down application (signal)...")
	default:
		log.Println("Shutting down application (context canceled)...")
	}

	app.cancel()

	done := make(chan struct{})
	defer close(done)

	go forceOnSignal(stop, done, bySignal)

	stopErr := app.stop()

	if late := app.takeFatal(); late != nil {
		log.Printf("Fatal error during shutdown: %v", late)
		fatal = errors.Join(fatal, late)
	}

	return errors.Join(fatal, stopErr)
}

// forceOnSignal Принудительный выход по сигналу во время остановки: если остановку начал сигнал —
// по следующему сигналу, иначе (Fail, отмена контекста) — по второму: один SIGTERM от оркестратора
// после Fail не обрывает stop hooks.
func forceOnSignal(stop <-chan os.Signal, done <-chan struct{}, bySignal bool) {
	need := 2
	if bySignal {
		need = 1
	}

	for received := 0; ; {
		select {
		case <-stop:
			received++
			if received >= need {
				log.Println("Forced shutdown.")
				exitFunc(1)

				return
			}

			log.Println("Signal received during shutdown; send it again to force exit.")
		case <-done:
			return
		}
	}
}

// takeFatal Ошибка из Fail, если она есть, без ожидания.
func (app *App) takeFatal() error {
	select {
	case err := <-app.errCh:
		return err
	default:
		return nil
	}
}

// stop Stop hooks и закрытие контейнера под жёстким пределом shutdownDeadline: hook, который не
// уважает ctx, не держит процесс дольше — WaitForShutdown вернёт ErrShutdownDeadline.
func (app *App) stop() error {
	result := make(chan error, 1)

	go func() { result <- app.runStop() }()

	limit := durationOr(app.stopDeadline, shutdownDeadline)

	deadline := time.NewTimer(limit)
	defer deadline.Stop()

	select {
	case err := <-result:
		if err == nil {
			log.Println("Application stopped gracefully.")
		}

		return err
	case <-deadline.C:
		log.Printf("Shutdown deadline %s exceeded, not waiting for the remaining stop hooks.", limit)

		return ErrShutdownDeadline
	}
}

func (app *App) runStop() error {
	var errs []error

	hooksCtx, cancelHooks := context.WithTimeout(context.Background(), durationOr(app.shutdownTimeout, stopHooksTimeout))
	defer cancelHooks()

	app.mu.Lock()
	hooks := append([]func(context.Context) error(nil), app.stopHooks...)
	app.mu.Unlock()

	for i := len(hooks) - 1; i >= 0; i-- {
		hook := hooks[i]
		if err := safeCall("stop hook", func() error { return hook(hooksCtx) }); err != nil {
			log.Printf("Shutdown hook error: %v", err)
			errs = append(errs, err)
		}
	}

	// Зависимости закрываются после остановки kernel'ов, которые их используют, со своим бюджетом времени
	if app.Container != nil {
		closeCtx, cancelClose := context.WithTimeout(context.Background(), durationOr(app.closeTimeout, containerCloseTimeout))
		defer cancelClose()

		if err := safeCall("container close", func() error { return app.Container.Close(closeCtx) }); err != nil {
			log.Printf("Container close error: %v", err)
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

func durationOr(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}

	return def
}

// safeCall Паника в fn — ошибка, остальные шаги остановки выполняются.
func safeCall(what string, fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%s panic: %v", what, r)
		}
	}()

	return fn()
}

// Fail — аварийная остановка: WaitForShutdown останавливает приложение и возвращает err.
// Можно вызывать до инициализации приложения; повторная ошибка только логируется.
func (app *App) Fail(err error) {
	if err == nil {
		return
	}

	_ = app.ensureInit()

	select {
	case app.errCh <- err:
	default:
		log.Printf("Fatal error (shutdown already requested): %v", err)
	}

	if app.cancel != nil {
		app.cancel()
	}
}

func (app *App) SetEnvFiles(paths ...string) *App {
	app.EnvFilePaths = paths

	return app
}
