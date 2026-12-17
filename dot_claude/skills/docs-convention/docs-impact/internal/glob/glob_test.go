package glob

import (
	"errors"
	"testing"
)

func TestMatch(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		path    string
		want    bool
		wantErr bool
	}{
		{name: "double star matches file in package", pattern: "internal/config/**", path: "internal/config/load.go", want: true},
		{name: "double star matches nested file", pattern: "internal/config/**", path: "internal/config/sub/x.go", want: true},
		{name: "double star matches zero segments", pattern: "internal/config/**", path: "internal/config", want: true},
		{name: "double star does not match sibling package", pattern: "internal/config/**", path: "internal/configx/a.go", want: false},
		{name: "leading double star", pattern: "**/flags.go", path: "cmd/server/flags.go", want: true},
		{name: "middle double star", pattern: "a/**/z.go", path: "a/b/c/z.go", want: true},
		{name: "middle double star zero segments", pattern: "a/**/z.go", path: "a/z.go", want: true},
		{name: "single star stays in one segment", pattern: "internal/*", path: "internal/config/load.go", want: false},
		{name: "single star in name", pattern: "migrations/*_alerts*.sql", path: "migrations/0003_alerts_init.sql", want: true},
		{name: "exact file", pattern: "cmd/server/flags.go", path: "cmd/server/flags.go", want: true},
		{name: "exact file differs", pattern: "cmd/server/flags.go", path: "cmd/server/main.go", want: false},
		{name: "dotfile", pattern: "deploy/.env.example", path: "deploy/.env.example", want: true},
		{name: "empty pattern", pattern: "", path: "a", wantErr: true},
		{name: "absolute pattern", pattern: "/internal/**", path: "internal/a.go", wantErr: true},
		{name: "parent segment", pattern: "../x/**", path: "x/a.go", wantErr: true},
		{name: "bad bracket", pattern: "internal/[a", path: "internal/a", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Match(tt.pattern, tt.path)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Match(%q, %q) error = %v, wantErr %v", tt.pattern, tt.path, err, tt.wantErr)
			}
			if err != nil && !errors.Is(err, ErrInvalidPattern) {
				t.Errorf("Match(%q) error = %v, want ErrInvalidPattern", tt.pattern, err)
			}
			if got != tt.want {
				t.Errorf("Match(%q, %q) = %v, want %v", tt.pattern, tt.path, got, tt.want)
			}
		})
	}
}

func TestEscape(t *testing.T) {
	tests := []struct {
		name    string
		literal string
		path    string
		want    bool
	}{
		{name: "plain name is unchanged", literal: "internal/config", path: "internal/config/a.go", want: true},
		{name: "brackets match themselves", literal: "cmd/[odd]", path: "cmd/[odd]/a.go", want: true},
		{name: "brackets are not a class", literal: "cmd/[odd]", path: "cmd/o/a.go", want: false},
		{name: "star matches only a star", literal: "a*b", path: "a*b/x", want: true},
		{name: "star does not match other text", literal: "a*b", path: "axyzb/x", want: false},
		{name: "question mark and backslash", literal: `q?\z`, path: `q?\z/x`, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pattern := Escape(tt.literal) + "/**"
			got, err := Match(pattern, tt.path)
			if err != nil {
				t.Fatalf("Match(%q) error = %v", pattern, err)
			}
			if got != tt.want {
				t.Errorf("Match(%q, %q) = %v, want %v", pattern, tt.path, got, tt.want)
			}
		})
	}
}
