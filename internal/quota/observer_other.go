//go:build !windows || !amd64

package quota

import "context"

type unavailable struct{}

func NewObserver() Observer                        { return unavailable{} }
func (unavailable) Observe(context.Context) Result { return Result{Status: Unsupported} }
