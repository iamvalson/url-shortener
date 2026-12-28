package main

import "testing"

func TestIsValidURL(t *testing.T) {
	tests := []struct{
		input string
		want bool
	}{
		{"https://example.com", true},
		{"hello", false},
	}

	for _, tc := range tests {
		got := isValidURL(tc.input)
		if got != tc.want {
			t.Errorf("isValidURL(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}
}