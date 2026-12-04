package watch

import (
	"context"
	"errors"
	"testing"
)

// stubSource returns fixed block/transfer data or a fixed error, and counts calls.
type stubSource struct {
	head        uint64
	trs         []Transfer
	blockErr    error
	transferErr error
	blockCalls  int
	logCalls    int
}

func (s *stubSource) BlockNumber(ctx context.Context) (uint64, error) {
	s.blockCalls++
	return s.head, s.blockErr
}

func (s *stubSource) Transfers(ctx context.Context, from, to uint64) ([]Transfer, error) {
	s.logCalls++
	return s.trs, s.transferErr
}

func TestFallbackPrimaryOK(t *testing.T) {
	primary := &stubSource{head: 100, trs: []Transfer{{}}}
	archive := &stubSource{}
	fallback := NewFallbackSource(primary, archive)

	head, err := fallback.BlockNumber(context.Background())
	if err != nil || head != 100 {
		t.Fatalf("BlockNumber = %d, %v; want 100, nil", head, err)
	}
	res, err := fallback.Transfers(context.Background(), 0, 10)
	if err != nil {
		t.Fatalf("Transfers: %v", err)
	}
	if len(res) != 1 {
		t.Fatalf("expected 1 transfer, got %d", len(res))
	}
	if primary.blockCalls != 1 || primary.logCalls != 1 {
		t.Fatalf("primary calls = block:%d logs:%d; want 1 each", primary.blockCalls, primary.logCalls)
	}
	if archive.blockCalls != 0 || archive.logCalls != 0 {
		t.Fatalf("archive should not be called on primary success; got block:%d logs:%d", archive.blockCalls, archive.logCalls)
	}
}

func TestFallbackArchiveWhenPrimaryFails(t *testing.T) {
	primary := &stubSource{blockErr: errors.New("primary block error"), transferErr: errors.New("primary logs error")}
	archive := &stubSource{head: 99, trs: []Transfer{{}}}
	fallback := NewFallbackSource(primary, archive)

	head, err := fallback.BlockNumber(context.Background())
	if err != nil {
		t.Fatalf("BlockNumber: %v", err)
	}
	if head != 99 {
		t.Fatalf("BlockNumber = %d, want 99", head)
	}
	res, err := fallback.Transfers(context.Background(), 0, 10)
	if err != nil {
		t.Fatalf("Transfers: %v", err)
	}
	if len(res) != 1 {
		t.Fatalf("expected 1 transfer, got %d", len(res))
	}
	if primary.blockCalls != 1 || primary.logCalls != 1 {
		t.Fatalf("primary calls = block:%d logs:%d; want 1 each", primary.blockCalls, primary.logCalls)
	}
	if archive.blockCalls != 1 || archive.logCalls != 1 {
		t.Fatalf("archive calls = block:%d logs:%d; want 1 each", archive.blockCalls, archive.logCalls)
	}
}

func TestFallbackBothFail(t *testing.T) {
	errA := errors.New("primary error")
	errB := errors.New("archive error")

	primary := &stubSource{blockErr: errA, transferErr: errA}
	archive := &stubSource{blockErr: errB, transferErr: errB}
	fallback := NewFallbackSource(primary, archive)

	if _, err := fallback.BlockNumber(context.Background()); err == nil {
		t.Fatal("expected BlockNumber error, got nil")
	} else if !errors.Is(err, errA) || !errors.Is(err, errB) {
		t.Fatalf("BlockNumber must preserve both errors, got %v", err)
	}
	if _, err := fallback.Transfers(context.Background(), 0, 10); err == nil {
		t.Fatal("expected Transfers error, got nil")
	} else if !errors.Is(err, errA) || !errors.Is(err, errB) {
		t.Fatalf("Transfers must preserve both errors, got %v", err)
	}
}
