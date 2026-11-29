package application

import (
	"context"
	"time"
)

type SessionOperation struct {
	Workspace string
	ThreadID  string
	Token     string
}

type SessionOperationState uint8

const (
	SessionOperationAcquired SessionOperationState = iota
	SessionOperationDeleted
	SessionOperationConflict
)

type SessionOperationStore interface {
	Acquire(context.Context, SessionOperation, time.Time, time.Time) (SessionOperationState, error)
	Release(context.Context, SessionOperation) error
}

type SessionOperations struct {
	store SessionOperationStore
	now   func() time.Time
}

func NewSessionOperations(store SessionOperationStore, now func() time.Time) SessionOperations {
	return SessionOperations{store: store, now: now}
}

func (s SessionOperations) Acquire(ctx context.Context, command SessionOperation) (SessionOperationState, error) {
	now := s.now()
	return s.store.Acquire(ctx, command, now, now.Add(30*time.Second))
}

func (s SessionOperations) Release(ctx context.Context, command SessionOperation) error {
	return s.store.Release(ctx, command)
}
