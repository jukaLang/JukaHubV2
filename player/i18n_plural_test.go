package main

import "testing"

func TestPluralFormRussian(t *testing.T) {
	cases := []struct {
		n    int
		want string
	}{
		{1, "one"}, {21, "one"}, {101, "one"},
		{2, "few"}, {3, "few"}, {4, "few"}, {22, "few"},
		{5, "many"}, {11, "many"}, {14, "many"}, {20, "many"}, {25, "many"},
		{0, "many"},
	}
	for _, c := range cases {
		if got := pluralForm("ru", c.n); got != c.want {
			t.Errorf("ru %d: got %s want %s", c.n, got, c.want)
		}
	}
}

func TestPluralFormEnglish(t *testing.T) {
	if pluralForm("en", 1) != "one" {
		t.Fatal("en 1")
	}
	if pluralForm("en", 2) != "other" {
		t.Fatal("en 2")
	}
}
