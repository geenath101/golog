package golog

import (
	"context"
	"fmt"
	"io"
	"log/slog"
)

// configuration of the library
type Config struct {
	Service string // name of the module you want to log
	Env     string // which env logs comming from , dev, staging, prod
	Level   string
	Version string
	LogText string // for now support only json
	Output  io.Writer
}

// set the Variable Logger level , so that if needed can be changed at time from a end point
var Level = new(slog.LevelVar)

func New(cfg Config) *slog.Logger {
	//if len(cfg.Output) == 0 {
	//cfg.Output = os.Stdout
	//}
	if err := Level.UnmarshalText([]byte(cfg.Level)); err != nil {
		fmt.Print("Unable to parse the log level from configuration . Please check the configs ")
	}
	// for now support only json hanler.
	h := slog.NewJSONHandler(cfg.Output, &slog.HandlerOptions{
		Level:     Level,
		AddSource: true,
		//ReplaceAttr: redact,
	})

	// return slog.New(h).With(
	// 	slog.String("service", cfg.Service),
	// 	slog.String("env", cfg.Env),
	// )

	return slog.New(contextHandler{h}).With(
		slog.String("service", cfg.Service),
		slog.String("env", cfg.Env),
	)
}

// Context information - request id , user_id etc
type ContextInfoKey struct{}

func AddContext(ctx context.Context, attrs ...slog.Attr) context.Context {
	// casting returned type of Value function to []slog.Attr
	existing, ok := ctx.Value(ContextInfoKey{}).([]slog.Attr)
	if !ok {
		fmt.Print("Value missing for context key")
	}
	all := append(append([]slog.Attr{}, existing...), attrs...)
	return context.WithValue(ctx, ContextInfoKey{}, all)
}

type contextHandler struct{ slog.Handler }

// these are not overridings but decorations
func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if attrs, ok := ctx.Value(ContextInfoKey{}).([]slog.Attr); ok {
		r.AddAttrs(attrs...)
	}
	return h.Handler.Handle(ctx, r)
}

// These keep the wrapper
// these are not overridings but decorations
func (h contextHandler) WithAttrs(a []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(a)}
}

// these are not overridings but decorations
func (h contextHandler) WithGroup(n string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(n)}
}
