package config

import (
	"reflect"
	"testing"
)

func TestGetEnvAsIntSlice(t *testing.T) {
	def := []int{3, 7, 14}
	cases := []struct {
		name  string
		value string
		set   bool
		want  []int
	}{
		{"not set", "", false, def},
		{"set", "1, 2,5", true, []int{1, 2, 5}},
		{"empty", "", true, def},
		{"not a number", "3,x,14", true, def},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.set {
				t.Setenv("TEST_LADDER_DAYS", tc.value)
			}
			if got := getEnvAsIntSlice("TEST_LADDER_DAYS", def); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}
