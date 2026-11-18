package app

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/exgamer/gosdk-core/pkg/di"
)

// orderLog Журнал вызовов kernel'ов: init:a, start:a, stop:a.
type orderLog struct {
	mu    sync.Mutex
	calls []string
}

func (l *orderLog) add(s string) {
	l.mu.Lock()
	l.calls = append(l.calls, s)
	l.mu.Unlock()
}

func (l *orderLog) get() []string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return append([]string(nil), l.calls...)
}

type depValue struct{ from string }

// recKernel Пишет вызовы в журнал; needs — имя kernel'а, чью регистрацию в контейнере читает Init.
type recKernel struct {
	name     string
	needs    string
	startErr error
	log      *orderLog
}

func (k *recKernel) Name() string { return k.name }

func (k *recKernel) Init(a *App) error {
	k.log.add("init:" + k.name)

	if k.needs != "" {
		v, err := di.ResolveNamed[*depValue](a.Container, k.needs)
		if err != nil || v.from != k.needs {
			return errors.New(k.name + " needs " + k.needs)
		}
	}

	di.RegisterNamed(a.Container, k.name, &depValue{from: k.name})

	return nil
}

func (k *recKernel) Start(*App) error {
	k.log.add("start:" + k.name)

	return k.startErr
}

func (k *recKernel) Stop(context.Context) error {
	k.log.add("stop:" + k.name)

	return nil
}

func TestKernelManager_RegistrationOrder(t *testing.T) {
	boom := errors.New("boom")

	cases := []struct {
		name      string
		startErrs map[string]error
		wantRun   error
		want      []string
	}{
		{
			name: "init and start in order, stop reversed",
			want: []string{
				"init:a", "init:b", "init:c",
				"start:a", "start:b", "start:c",
				"stop:c", "stop:b", "stop:a",
			},
		},
		{
			name:      "start error stops the following kernels",
			startErrs: map[string]error{"b": boom},
			wantRun:   boom,
			want: []string{
				"init:a", "init:b", "init:c",
				"start:a", "start:b", "stop:b",
				"stop:a",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// порядок map случаен: повторяем, чтобы поймать перестановку
			for range 30 {
				log := &orderLog{}
				a := newTestApp(t)

				err := a.RegisterAndInitKernels(
					&recKernel{name: "a", log: log, startErr: tc.startErrs["a"]},
					&recKernel{name: "b", needs: "a", log: log, startErr: tc.startErrs["b"]},
					&recKernel{name: "c", needs: "b", log: log, startErr: tc.startErrs["c"]},
				)
				if err != nil {
					t.Fatalf("RegisterAndInitKernels: %v", err)
				}

				if err := a.RunAll(); !errors.Is(err, tc.wantRun) {
					t.Fatalf("RunAll = %v, want %v", err, tc.wantRun)
				}

				a.cancel()

				if err := a.WaitForShutdown(); err != nil {
					t.Fatalf("WaitForShutdown = %v, want nil", err)
				}

				if got := log.get(); !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("calls = %v, want %v", got, tc.want)
				}
			}
		})
	}
}
