package usage

import (
	"context"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/sqlitefile"
)

// retryBusy is [sqlitefile.Retry] with the codes of this package: a file that stayed locked is [CodeDatabaseBusy],
// and an ended context is [CodeCancelled].
func retryBusy(ctx context.Context, wait time.Duration, try func() error) error {
	err := sqlitefile.Retry(ctx, wait, try)
	switch {
	case sqlitefile.IsBusy(err):
		return errorf(CodeDatabaseBusy, err, "another program holds the usage database locked")
	case err != nil && err == ctx.Err():
		return cancelled(err)
	}
	return err
}
