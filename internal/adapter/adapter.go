package adapter

import (
	"context"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

// SpecAdapter loads an OpenAPI spec into a Contract.
type SpecAdapter interface {
	Load() (*ir.Contract, error)
}

// SyncOptions configures incremental sync back to a writable platform.
type SyncOptions struct {
	TargetFolderPath string
	TargetFolderID   int
	YApiCat          string
	YApiMerge        string
	OverwriteBehavior string
	DryRun           bool
}

// SyncResult is the outcome of a sync operation.
type SyncResult struct {
	Preview   bool
	Updated   int
	RawDetail string
}

// SyncAdapter loads specs and can push an OpenAPI 3.0.3 incremental patch.
type SyncAdapter interface {
	SpecAdapter
	Sync(ctx context.Context, patchOAS []byte, opts SyncOptions) (*SyncResult, error)
}