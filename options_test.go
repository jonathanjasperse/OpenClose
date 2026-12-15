package main

import (
	"testing"

	"openclose/internal/store"
)

func TestValidateOptionsChecksEachCacheHalf(t *testing.T) {
	for _, o := range []store.ModelOptions{
		{},
		{Context: 4096, KeyBits: 8, ValueBits: 4},
		{Context: maxContext, KeyBits: 32, ValueBits: 16},
		{KeyBits: 4}, // the value half stays on Auto
	} {
		if err := validateOptions(o); err != nil {
			t.Errorf("%+v rejected: %v", o, err)
		}
	}
	for _, o := range []store.ModelOptions{
		{Context: 4095},
		{Context: maxContext + 1},
		{KeyBits: 5},
		{ValueBits: 2},
	} {
		if validateOptions(o) == nil {
			t.Errorf("%+v accepted", o)
		}
	}
}

func TestModelContextForUnknownModel(t *testing.T) {
	if r := (&App{}).ModelContext("no-such-model"); r.Max != maxContext || r.Auto != 8192 {
		t.Fatalf("got %+v", r)
	}
}
