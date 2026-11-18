# pkg/context

## AppInfo

`WithAppInfo` / `GetAppInfoFromContext` — сведения о приложении в контексте.

## CorrelationID — сквозной id корреляции

Один id на всю цепочку обработки: входящий запрос или сообщение, исходящие вызовы, публикации, логи и
события трекера ошибок. Ядро хранит только значение в `context.Context`; транспортные пакеты SDK сами
читают его из входящих данных и передают дальше.

```go
import sdkctx "<модуль gosdk-core>/pkg/context"

ctx = sdkctx.WithCorrelationID(ctx, id) // положить (пустой id не кладётся)
id := sdkctx.CorrelationID(ctx)         // прочитать; нет — ""
ctx, id = sdkctx.EnsureCorrelationID(ctx) // есть — как есть, нет — новый UUIDv4
id = sdkctx.NewCorrelationID()           // новый UUIDv4 без ctx
```

Ключ — неэкспортируемый тип: значение кладётся и читается только этими функциями.

При подключении OpenTelemetry trace id можно класть сюда же (`WithCorrelationID(ctx, traceID)` в начале
обработки) — пакеты SDK передадут его дальше как обычный id корреляции.
