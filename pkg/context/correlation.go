package context

import (
	"context"
	"crypto/rand"
	"encoding/hex"
)

// correlationIDKey Ключ сквозного id корреляции в контексте; свой тип исключает коллизию со строковыми ключами.
type correlationIDKey struct{}

// WithCorrelationID Кладёт сквозной id корреляции в контекст; читать — CorrelationID.
// Пустой id не кладётся — возвращается исходный ctx.
func WithCorrelationID(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}

	if ctx == nil {
		ctx = context.Background()
	}

	return context.WithValue(ctx, correlationIDKey{}, id)
}

// CorrelationID Читает id, положенный WithCorrelationID; "" — если ctx == nil или id нет.
func CorrelationID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}

	id, _ := ctx.Value(correlationIDKey{}).(string)

	return id
}

// EnsureCorrelationID Возвращает ctx с id корреляции и сам id: уже положенный — как есть,
// иначе новый UUIDv4.
func EnsureCorrelationID(ctx context.Context) (context.Context, string) {
	if id := CorrelationID(ctx); id != "" {
		return ctx, id
	}

	id := NewCorrelationID()

	return WithCorrelationID(ctx, id), id
}

// NewCorrelationID Новый случайный id корреляции в формате UUIDv4 — для единицы работы, которой нужен свой id
// независимо от ctx (сообщение без id, запуск команды).
func NewCorrelationID() string {
	var b [16]byte

	// crypto/rand.Read не возвращает ошибку (Go 1.24+): при сбое источника процесс падает.
	_, _ = rand.Read(b[:])

	b[6] = (b[6] & 0x0f) | 0x40 // версия 4
	b[8] = (b[8] & 0x3f) | 0x80 // вариант RFC 4122

	var out [36]byte

	hex.Encode(out[0:8], b[0:4])
	out[8] = '-'
	hex.Encode(out[9:13], b[4:6])
	out[13] = '-'
	hex.Encode(out[14:18], b[6:8])
	out[18] = '-'
	hex.Encode(out[19:23], b[8:10])
	out[23] = '-'
	hex.Encode(out[24:], b[10:16])

	return string(out[:])
}
