package main

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestViolations(t *testing.T) {
	lines := func(n int) string { return strings.Repeat("\n", n) }
	tests := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"flat program", map[string]string{"main.go": "package main", "store.go": "package main"}, nil},
		{"features and platform", map[string]string{
			"cmd/api/main.go":                      "package main\nimport _ \"app/internal/order\"",
			"internal/order/order.go":              "package order\nimport _ \"app/internal/user\"\nimport _ \"app/internal/platform/db\"",
			"internal/order/internal/price/tax.go": "package price",
			"internal/user/user.go":                "package user",
			"internal/platform/db/db.go":           "package db\nimport _ \"app/internal/platform/clock\"",
			"internal/platform/clock/clock.go":     "package clock",
		}, nil},
		{"library with public packages", map[string]string{"lib.go": "package app", "codec/codec.go": "package codec"}, nil},
		{"package outside internal", map[string]string{"main.go": "package main", "order/order.go": "package order"}, []string{"layout order"}},
		{"main outside cmd", map[string]string{"internal/order/main.go": "package main"}, []string{"layout internal/order"}},
		{"open feature part", map[string]string{"main.go": "package main", "internal/order/price/price.go": "package price"}, []string{"nesting internal/order/price"}},
		{"platform imports feature", map[string]string{
			"main.go":                    "package main",
			"internal/order/order.go":    "package order",
			"internal/platform/db/db.go": "package db\nimport _ \"app/internal/order\"",
		}, []string{"direction internal/platform/db app/internal/order"}},
		{"role name", map[string]string{"main.go": "package main", "internal/services/order.go": "package services"}, []string{"name internal/services"}},
		{"main at the limit", map[string]string{"main.go": "package main" + lines(500)}, nil},
		{"main over the limit", map[string]string{"a.go": "package main" + lines(300), "b.go": "package main" + lines(201)}, []string{"size ."}},
		{"feature over the limit", map[string]string{"main.go": "package main", "internal/order/order.go": "package order" + lines(2001)}, []string{"size internal/order"}},
		{"generator script", map[string]string{"main.go": "package main", "internal/order/order.go": "package order", "internal/order/gen.go": "//go:build ignore\n\npackage main"}, nil},
		{"generator script with another tag", map[string]string{"main.go": "package main", "internal/order/order.go": "package order", "internal/order/gen.go": "//go:build ignore && tools\n\npackage main"}, nil},
		{"generator script with a plus build line", map[string]string{"main.go": "package main", "internal/order/order.go": "package order", "internal/order/gen.go": "// +build ignore\n// +build tools\n\npackage main"}, nil},
		{"plus build line next to the package clause", map[string]string{"main.go": "package main", "order/order.go": "// +build ignore\npackage order"}, []string{"layout order"}},
		{"plus build line replaced by go:build", map[string]string{"main.go": "package main", "order/order.go": "// +build ignore\n\n//go:build linux || !linux\n\npackage order"}, []string{"layout order"}},
		{"last line without a newline", map[string]string{"main.go": "package main" + lines(500) + "var x int"}, []string{"size ."}},
		{"platform file", map[string]string{"main.go": "package main", "order/order.go": "//go:build !linux\n\npackage order"}, []string{"layout order"}},
		{"import from a skipped directory", map[string]string{
			"main.go":                 "package main",
			"internal/order/order.go": "package order\nimport _ \"app/internal/testdata/tax\"",
		}, []string{"hidden internal/order app/internal/testdata/tax"}},
		{"tests do not count", map[string]string{"main.go": "package main", "main_test.go": "package main" + lines(900)}, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			files := map[string][]byte{}
			for name, source := range test.files {
				files[name] = []byte(source)
			}
			found, err := violations("app", files)
			if err != nil {
				t.Fatal(err)
			}
			got := slices.Sorted(maps.Keys(found))
			if !slices.Equal(got, test.want) {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}
