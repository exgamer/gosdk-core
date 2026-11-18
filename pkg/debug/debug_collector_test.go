package debug

import (
	"encoding/json"
	"strconv"
	"sync"
	"testing"
	"time"
)

// TestDebugCollector_Concurrent Шаги, statement'ы, Meta и сериализация из разных горутин (запускать с -race).
func TestDebugCollector_Concurrent(t *testing.T) {
	cases := []struct {
		name    string
		workers int
		perG    int
	}{
		{name: "few", workers: 4, perG: 50},
		{name: "many", workers: 32, perG: 20},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := NewDebugCollector()

			var wg sync.WaitGroup

			for g := range tc.workers {
				wg.Add(1)

				go func() {
					defer wg.Done()

					for i := range tc.perG {
						d.AddStep("step")
						d.AddStatement("sql", time.Microsecond, "select "+strconv.Itoa(i))
						d.AddStatement("cache", time.Microsecond, i)
						d.SetMeta("g"+strconv.Itoa(g), i)
						d.CalculateTotalTime()

						if _, err := json.Marshal(d); err != nil {
							t.Errorf("marshal: %v", err)
						}
					}
				}()
			}

			wg.Wait()

			want := tc.workers * tc.perG
			if got := d.Cat("sql").Count; got != want {
				t.Errorf("sql count = %d, want %d", got, want)
			}
			if got := len(d.Steps); got != want {
				t.Errorf("steps = %d, want %d", got, want)
			}

			var out map[string]any
			data, err := json.Marshal(d)
			if err != nil || json.Unmarshal(data, &out) != nil {
				t.Fatalf("marshal: %v", err)
			}
			if _, ok := out["cats"]; !ok {
				t.Errorf("json = %s, want cats", data)
			}
		})
	}
}
