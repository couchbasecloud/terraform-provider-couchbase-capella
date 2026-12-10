package acceptance_tests

import (
	"errors"
	"fmt"
	"log"
)

// bestEffort runs teardown steps without stopping at the first failure, so one
// stuck resource does not leak every fixture after it (AV-154699).
type bestEffort struct {
	errs []error
}

// try runs fn, logs and records its error, and reports whether it succeeded so
// a caller can skip a destroy wait whose delete failed.
func (b *bestEffort) try(step string, fn func() error) bool {
	if err := fn(); err != nil {
		log.Printf("cleanup: %s: %v", step, err)
		b.errs = append(b.errs, fmt.Errorf("%s: %w", step, err))
		return false
	}
	return true
}

func (b *bestEffort) err() error {
	return errors.Join(b.errs...)
}
