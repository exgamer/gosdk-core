package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	stdlog "log"

	"github.com/exgamer/gosdk-core/pkg/di"
)

// newTestApp Приложение без .env с короткими пределами остановки.
func newTestApp(t *testing.T) *App {
	t.Helper()

	a := NewApp().SetEnvFiles(t.TempDir() + "/absent.env")
	a.stopDeadline = 2 * time.Second
	a.closeTimeout = time.Second

	return a
}

// captureStdLog Перенаправляет стандартный log (им пишет остановка) в буфер.
func captureStdLog(t *testing.T) *syncBuffer {
	t.Helper()

	buf := &syncBuffer{}
	prevOut, prevFlags := stdlog.Writer(), stdlog.Flags()

	stdlog.SetOutput(buf)
	t.Cleanup(func() {
		stdlog.SetOutput(prevOut)
		stdlog.SetFlags(prevFlags)
	})

	return buf
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// shutdownCloser Зависимость контейнера: запоминает, был ли её ctx уже истёкшим при закрытии.
type shutdownCloser struct {
	ctxErr atomic.Value
}

func (c *shutdownCloser) Shutdown(ctx context.Context) error {
	c.ctxErr.Store(errOrNone(ctx.Err()))

	return nil
}

type none struct{}

func errOrNone(err error) any {
	if err == nil {
		return none{}
	}

	return err
}

func TestApp_WaitForShutdown(t *testing.T) {
	boom := errors.New("boom")

	cases := []struct {
		name string
		// run Готовит приложение и запускает остановку; journal — порядок вызова hooks
		run       func(t *testing.T, a *App, journal *orderLog)
		wantErrIs error
		wantErr   string
		wantLog   string
		wantCalls []string
	}{
		{
			name: "Fail returns its error, hooks reversed",
			run: func(t *testing.T, a *App, j *orderLog) {
				mustInit(t, a)
				a.AddStopHook(hookRec(j, "1"))
				a.AddStopHook(hookRec(j, "2"))
				a.Fail(boom)
			},
			wantErrIs: boom,
			wantLog:   "fatal error): boom",
			wantCalls: []string{"2", "1"},
		},
		{
			name: "context canceled without Fail is graceful",
			run: func(t *testing.T, a *App, j *orderLog) {
				mustInit(t, a)
				a.AddStopHook(hookRec(j, "1"))
				a.cancel()
			},
			wantCalls: []string{"1"},
		},
		{
			name: "hook added before init is called",
			run: func(t *testing.T, a *App, j *orderLog) {
				a.AddStopHook(hookRec(j, "early"))
				mustInit(t, a)
				a.AddStopHook(hookRec(j, "late"))
				a.cancel()
			},
			wantCalls: []string{"late", "early"},
		},
		{
			name: "Fail before init",
			run: func(t *testing.T, a *App, j *orderLog) {
				a.AddStopHook(hookRec(j, "1"))
				a.Fail(boom)
			},
			wantErrIs: boom,
			wantCalls: []string{"1"},
		},
		{
			name: "hook panic does not skip the others",
			run: func(t *testing.T, a *App, j *orderLog) {
				mustInit(t, a)
				a.AddStopHook(hookRec(j, "1"))
				a.AddStopHook(func(context.Context) error { panic("kaboom") })
				a.AddStopHook(hookRec(j, "3"))
				a.cancel()
			},
			wantErr:   "stop hook panic: kaboom",
			wantCalls: []string{"3", "1"},
		},
		{
			name: "hook error is returned",
			run: func(t *testing.T, a *App, j *orderLog) {
				mustInit(t, a)
				a.AddStopHook(func(context.Context) error { return boom })
				a.cancel()
			},
			wantErrIs: boom,
		},
		{
			name: "hook ignoring ctx hits the deadline",
			run: func(t *testing.T, a *App, j *orderLog) {
				mustInit(t, a)
				a.stopDeadline = 100 * time.Millisecond
				release := make(chan struct{})
				t.Cleanup(func() { close(release) })
				a.AddStopHook(func(context.Context) error { <-release; return nil })
				a.cancel()
			},
			wantErrIs: ErrShutdownDeadline,
		},
		{
			name: "init error is returned",
			run: func(t *testing.T, a *App, j *orderLog) {
				a.SetEnvFiles(t.TempDir()) // каталог вместо файла — ошибка чтения .env
				a.AddStopHook(hookRec(j, "1"))
			},
			wantErr:   "read",
			wantLog:   "init error",
			wantCalls: []string{"1"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := captureStdLog(t)
			a := newTestApp(t)
			journal := &orderLog{}

			tc.run(t, a, journal)

			err := a.WaitForShutdown()

			switch {
			case tc.wantErrIs != nil:
				if !errors.Is(err, tc.wantErrIs) {
					t.Fatalf("err = %v, want %v", err, tc.wantErrIs)
				}
			case tc.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
			default:
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
			}

			if tc.wantLog != "" && !strings.Contains(out.String(), tc.wantLog) {
				t.Errorf("log = %q, want containing %q", out.String(), tc.wantLog)
			}

			if tc.wantCalls != nil {
				if got := journal.get(); strings.Join(got, ",") != strings.Join(tc.wantCalls, ",") {
					t.Errorf("hooks = %v, want %v", got, tc.wantCalls)
				}
			}

			// повторный вызов — тот же результат, hooks не вызываются снова
			if again := a.WaitForShutdown(); !errors.Is(again, err) && again != err {
				t.Errorf("second WaitForShutdown = %v, want %v", again, err)
			}
		})
	}
}

// TestApp_FailAlwaysReturnsError Fail кладёт ошибку и отменяет контекст: select не должен терять ошибку.
func TestApp_FailAlwaysReturnsError(t *testing.T) {
	captureStdLog(t)

	boom := errors.New("boom")

	for i := range 200 {
		a := newTestApp(t)
		mustInit(t, a)

		go a.Fail(boom)

		if err := a.WaitForShutdown(); !errors.Is(err, boom) {
			t.Fatalf("iteration %d: err = %v, want boom", i, err)
		}
	}
}

func TestApp_ContainerCloseGetsOwnContext(t *testing.T) {
	captureStdLog(t)

	a := newTestApp(t)
	mustInit(t, a)

	a.shutdownTimeout = 50 * time.Millisecond

	closer := &shutdownCloser{}
	di.Register(a.Container, func() *shutdownCloser { return closer })

	if _, err := di.Resolve[*shutdownCloser](a.Container); err != nil {
		t.Fatalf("resolve: %v", err)
	}

	// hook съедает весь свой бюджет
	a.AddStopHook(func(ctx context.Context) error { <-ctx.Done(); return nil })
	a.cancel()

	if err := a.WaitForShutdown(); err != nil {
		t.Fatalf("WaitForShutdown = %v", err)
	}

	if got := closer.ctxErr.Load(); got != (none{}) {
		t.Fatalf("container ctx at close = %v, want not expired", got)
	}
}

func TestForceOnSignal(t *testing.T) {
	cases := []struct {
		name     string
		bySignal bool
		signals  int
		wantExit bool
	}{
		{name: "signal-started: next signal forces", bySignal: true, signals: 1, wantExit: true},
		{name: "after Fail: one SIGTERM does not force", bySignal: false, signals: 1, wantExit: false},
		{name: "after Fail: second signal forces", bySignal: false, signals: 2, wantExit: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			captureStdLog(t)

			exited := make(chan int, 1)
			prev := exitFunc
			exitFunc = func(code int) { exited <- code }
			t.Cleanup(func() { exitFunc = prev })

			stop := make(chan os.Signal, 2)
			done := make(chan struct{})
			finished := make(chan struct{})

			go func() {
				forceOnSignal(stop, done, tc.bySignal)
				close(finished)
			}()

			for range tc.signals {
				stop <- syscall.SIGTERM
			}

			select {
			case code := <-exited:
				if !tc.wantExit || code != 1 {
					t.Fatalf("exit(%d), wantExit=%v", code, tc.wantExit)
				}
			case <-time.After(100 * time.Millisecond):
				if tc.wantExit {
					t.Fatal("no forced exit")
				}
			}

			close(done)
			<-finished
		})
	}
}

func mustInit(t *testing.T, a *App) {
	t.Helper()

	if err := a.ensureInit(); err != nil {
		t.Fatalf("init: %v", err)
	}
}

func hookRec(j *orderLog, name string) func(context.Context) error {
	return func(context.Context) error {
		j.add(name)

		return nil
	}
}
