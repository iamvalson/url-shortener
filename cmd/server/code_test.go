package main

import (
	"os"
	"testing"

	"github.com/sqids/sqids-go"
)

func TestCodes(t *testing.T) {
	s, err := sqids.New(sqids.Options{MinLength: 6, Alphabet: os.Getenv("SQIDS_ALPHABET")})

	if err != nil {
		t.Fatal("failed to create encoder: ", err)
	}

	for i := range 5 {
		code, err := s.Encode([]uint64{uint64(i + 1)})

		if err != nil {
			t.Log("Encoding failed: ", err)
		}

		t.Log(code)
	}
}
