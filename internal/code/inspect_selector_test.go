package code

import (
	"errors"
	"testing"
)

func TestParseSelector(t *testing.T) {
	for _, tc := range []struct {
		input   string
		methods bool
		count   int
	}{
		{"example.com/p.Name", false, 1}, {"a/b.c.M", true, 2}, {"a/b.c.M", false, 1},
		{"a/b.Δ.Μ", true, 2}, {"a/b.T.init", true, 1}, {"a/b.init", true, 0},
		{"error", false, 0}, {"a/b._", true, 0}, {"../p.X", true, 0},
		{"/p.X", true, 0}, {"a//b.X", true, 0}, {"a\\b.X", true, 0},
		{"a:b.X", true, 0}, {"a/b.*T.M", true, 0}, {"a/b.T[int].M", true, 0},
		{"a/b.T._", true, 0}, {"a/b.X\n", true, 0}, {"a/\xff.X", true, 0},
	} {
		got, err := ParseSelector(tc.input, tc.methods)
		count := 0
		for _, c := range got.candidates {
			if c.path != "" {
				count++
			}
		}
		if count != tc.count || (err != nil) != (tc.count == 0) {
			t.Fatalf("ParseSelector = %+v, %v; want %d candidates", got, err, tc.count)
		}
		if tc.input == "a/b.c.M" && !tc.methods && got.candidates[0].path != "a/b.c" {
			t.Fatal("type path was split")
		}
	}
}

func FuzzParseSelector(f *testing.F) {
	for _, seed := range []string{"a/b.c.M", "a/b.T.init", "a/b.Δ", "a/b.*T.M", "a/b.T[int].M", "../p.X", "a/b.X\x00", "\xff"} {
		f.Add(seed, true)
	}
	f.Fuzz(func(t *testing.T, input string, methods bool) {
		a, errA := ParseSelector(input, methods)
		b, errB := ParseSelector(input, methods)
		if a != b || !errors.Is(errA, errB) {
			t.Fatal("nondeterministic selector")
		}
	})
}
