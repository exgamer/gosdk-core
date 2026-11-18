package debug

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// безопасный ключ (без коллизий со строками)
type ctxKey struct{}

var DebugCollectorKey = ctxKey{}

// AddDebugStep — удобный хелпер из бизнес-кода (где есть ctx)
func AddDebugStep(ctx context.Context, step string) {
	if dbg := GetDebugFromContext(ctx); dbg != nil {
		dbg.AddStep(step)
	}
}

// GetDebugFromContext достаёт коллектор из context.Context
func GetDebugFromContext(ctx context.Context) *DebugCollector {
	if ctx == nil {
		return nil
	}

	if dbg, ok := ctx.Value(DebugCollectorKey).(*DebugCollector); ok {
		return dbg
	}

	return nil
}

// WithDebugCollector кладёт коллектор в context
func WithDebugCollector(ctx context.Context, dbg *DebugCollector) context.Context {
	return context.WithValue(ctx, DebugCollectorKey, dbg)
}

func NewDebugCollector() *DebugCollector {
	return &DebugCollector{
		Start: time.Now(),
		Time:  make(map[string]any),
		Meta:  make(map[string]any),
		Steps: make([]string, 0),
		Cats:  make(map[string]*Category),
	}
}

// DebugCollector Сбор отладочной информации запроса. Методы безопасны для вызова из нескольких горутин
// (запросы к БД, кешу и внешним сервисам параллельно); json.Marshal коллектора — под той же блокировкой.
type DebugCollector struct {
	mu sync.Mutex

	Meta      map[string]any       `json:"meta,omitempty"`
	TotalTime string               `json:"total_time,omitempty"`
	Steps     []string             `json:"steps,omitempty"`
	Time      map[string]any       `json:"time,omitempty"`
	Cats      map[string]*Category `json:"cats,omitempty"` // <-- модульно, без SQL/HTTP

	Start time.Time `json:"-"`
}

type Category struct {
	TotalTime  string `json:"total_time,omitempty"`
	Count      int    `json:"count,omitempty"`
	Statements []any  `json:"statements,omitempty"`

	Duration time.Duration `json:"-"`
}

// Cat возвращает категорию (создаёт при отсутствии)
func (d *DebugCollector) Cat(name string) *Category {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.cat(name)
}

func (d *DebugCollector) cat(name string) *Category {
	if d.Cats == nil {
		d.Cats = map[string]*Category{}
	}
	if c, ok := d.Cats[name]; ok {
		return c
	}
	c := &Category{Statements: make([]any, 0)}
	d.Cats[name] = c
	return c
}

// AddStep добавляет шаг (удобно для бизнес-логики)
func (d *DebugCollector) AddStep(step string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.Steps = append(d.Steps, step)
}

// AddStatement добавляет statement в категорию и обновляет total по категории
func (d *DebugCollector) AddStatement(cat string, duration time.Duration, stmt any) {
	d.mu.Lock()
	defer d.mu.Unlock()

	c := d.cat(cat)
	c.Statements = append(c.Statements, stmt)
	c.Duration += duration
	c.Count++
	c.TotalTime = d.getDurationAsString(c.Duration)
}

func (d *DebugCollector) CalculateTotalTime() {
	d.mu.Lock()
	defer d.mu.Unlock()

	execTime := time.Since(d.Start)
	d.TotalTime = d.getDurationAsString(execTime)
}

// SetMeta записывает значение в Meta под блокировкой.
func (d *DebugCollector) SetMeta(key string, value any) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.Meta == nil {
		d.Meta = map[string]any{}
	}

	d.Meta[key] = value
}

// MarshalJSON Сериализация под блокировкой: ответ с debug не гоняется с запросами, которые ещё пишут шаги.
func (d *DebugCollector) MarshalJSON() ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	type plain DebugCollector

	return json.Marshal((*plain)(d))
}

// getDurationAsString - Duration в виде строки (s/ms/µs/ns)
func (d *DebugCollector) getDurationAsString(duration time.Duration) string {
	if duration >= time.Second {
		return fmt.Sprintf("%.3f s", duration.Seconds())
	}
	if duration >= time.Millisecond {
		return fmt.Sprintf("%.3f ms", float64(duration)/float64(time.Millisecond))
	}
	if duration >= time.Microsecond {
		return fmt.Sprintf("%.3f µs", float64(duration)/float64(time.Microsecond))
	}
	return fmt.Sprintf("%d ns", duration.Nanoseconds())
}
