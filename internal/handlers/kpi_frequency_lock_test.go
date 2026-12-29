package handlers

import (
	"testing"

	"github.com/automax/backend/internal/models"
)

func TestKPIFrequencyLocked(t *testing.T) {
	for status, want := range map[string]bool{
		"":         false,
		"draft":    false,
		"reviewed": false,
		"approved": true,
		"Active":   true,
		"closed":   true,
		"inactive": true,
	} {
		if got := models.KPIFrequencyLocked(status); got != want {
			t.Errorf("KPIFrequencyLocked(%q) = %v, want %v", status, got, want)
		}
	}
}

func TestSameKpiFrequency(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"quarterly", "quarterly", true},
		{"Quarterly", "quarterly", true},
		{"semi_annual", "Semi-Annual", true},
		{"annually", "Annual", true},
		{"monthly", "quarterly", false},
		{"", "quarterly", false},
		{"", "", true},
		{"weird", "WEIRD", true},
		{"weird", "monthly", false},
	}
	for _, c := range cases {
		if got := sameKpiFrequency(c.a, c.b); got != c.want {
			t.Errorf("sameKpiFrequency(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
