package domain_test

import (
	"testing"

	"github.com/oguzyildirim/sofra/internal/domain"
)

func TestFoldText(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"Ege Balık", "ege balik"},
		{"İSTANBUL", "istanbul"},
		{"IZGARA KÖFTE", "izgara kofte"},
		{"Şişli Çorba Ğ Ü", "sisli corba g u"},
	}
	for _, tt := range tests {
		if got := domain.FoldText(tt.in); got != tt.want {
			t.Errorf("FoldText(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
