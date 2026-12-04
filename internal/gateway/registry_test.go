//go:build !windows

package gateway

import (
	"testing"

	"github.com/bisonschweizag/gws-cli/internal/types"
)

func TestRegistryNoOps(t *testing.T) {
	if err := UpdateDownloadLocation(t.Context(), &types.Config{}); err != nil {
		t.Errorf("UpdateDownloadLocation() error = %v, want nil", err)
	}
	if err := CheckDownloadLocation(t.Context(), &types.Config{}); err != nil {
		t.Errorf("CheckDownloadLocation() error = %v, want nil", err)
	}
	if err := UpdateDownloadLocation(t.Context(), nil); err != nil {
		t.Errorf("UpdateDownloadLocation(nil) error = %v, want nil", err)
	}
	if err := CheckDownloadLocation(t.Context(), nil); err != nil {
		t.Errorf("CheckDownloadLocation(nil) error = %v, want nil", err)
	}
}
