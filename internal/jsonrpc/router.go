package jsonrpc

import (
	"context"
	"encoding/json/jsontext"
)

// HandlerFunc decodes params, calls the service and returns the result.
type HandlerFunc func(ctx context.Context, params jsontext.Value) (any, error)

// Dispatcher runs one method: a Router, or an app's type that embeds one.
type Dispatcher interface {
	Dispatch(ctx context.Context, method string, params jsontext.Value) (any, error)
}

// Router maps wire method names to handlers.
type Router[C Code] struct {
	routes map[string]HandlerFunc
}

// NewRouter returns an empty Router.
func NewRouter[C Code]() *Router[C] {
	return &Router[C]{routes: map[string]HandlerFunc{}}
}

// Handle registers method, replacing any handler it had.
func (r *Router[C]) Handle(method string, h HandlerFunc) { r.routes[method] = h }

// Dispatch runs one method or answers methodNotFound.
func (r *Router[C]) Dispatch(ctx context.Context, method string, params jsontext.Value) (any, error) {
	h, ok := r.routes[method]
	if !ok {
		return nil, Errorf(C(CodeMethodNotFound), "method %q does not exist", method)
	}
	return h(ctx, params)
}
