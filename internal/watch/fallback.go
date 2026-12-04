package watch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/mohsenm4/blockchain-insight/internal/logging"
)

// FallbackSource reads from primary, and asks archive when primary fails
// (for example: a public node that pruned old blocks or became unavailable).
type FallbackSource struct {
	primary, archive Source
}

func NewFallbackSource(primary, archive Source) FallbackSource {
	return FallbackSource{primary: primary, archive: archive}
}

func (s FallbackSource) BlockNumber(ctx context.Context) (uint64, error) {
	head, err := s.primary.BlockNumber(ctx)
	if err == nil {
		return head, nil
	}
	slog.Warn("primary RPC failed for block number; trying archive RPC", "err", logging.SafeError(err))
	archiveHead, archiveErr := s.archive.BlockNumber(ctx)
	if archiveErr != nil {
		return 0, errors.Join(
			fmt.Errorf("primary: %w", err),
			fmt.Errorf("archive: %w", archiveErr),
		)
	}
	return archiveHead, nil
}

func (s FallbackSource) Transfers(ctx context.Context, from, to uint64) ([]Transfer, error) {
	res, err := s.primary.Transfers(ctx, from, to)
	if err == nil {
		return res, nil
	}
	slog.Warn("primary RPC failed for transfer logs; trying archive RPC", "from", from, "to", to, "err", logging.SafeError(err))

	archiveRes, archiveErr := s.archive.Transfers(ctx, from, to)
	if archiveErr != nil {
		return nil, errors.Join(
			fmt.Errorf("primary: %w", err),
			fmt.Errorf("archive: %w", archiveErr),
		)
	}
	return archiveRes, nil
}
