package service

import "context"

// Actor identifica quién ejecuta una mutación, para audit_log y movimientos.
type Actor struct {
	ID        string
	IP        string
	UserAgent string
}

type actorKey struct{}

// WithActor adjunta el actor al contexto de la petición.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorFrom recupera el actor (vacío en procesos de fondo).
func ActorFrom(ctx context.Context) Actor {
	if v, ok := ctx.Value(actorKey{}).(Actor); ok {
		return v
	}
	return Actor{}
}

type documentKey struct{}

// WithDocument etiqueta los movimientos de stock con el documento que los
// originó (emisión o nota de crédito).
func WithDocument(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, documentKey{}, id)
}

// DocumentFrom recupera el documento asociado al contexto.
func DocumentFrom(ctx context.Context) string {
	if v, ok := ctx.Value(documentKey{}).(string); ok {
		return v
	}
	return ""
}
