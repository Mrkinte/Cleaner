package quarantine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestGuardValidate(t *testing.T) {
	root := t.TempDir()
	valid := filepath.Join(root, "app-a")
	if err := os.MkdirAll(valid, 0o750); err != nil {
		t.Fatal(err)
	}
	symlink := filepath.Join(root, "link")
	if err := os.Symlink(valid, symlink); err != nil {
		t.Fatal(err)
	}

	guard := Guard{Roots: []string{root}}

	tests := []struct {
		name    string
		path    string
		wantErr error
	}{
		{"合法子目录", valid, nil},
		{"受管根本身", root, ErrIsRoot},
		{"根目录", "/", ErrIsRoot},
		{"越界路径", filepath.Join(filepath.Dir(root), "other"), ErrOutsideRoots},
		{"相对路径", "app-a", ErrOutsideRoots},
		{"空路径", "", ErrOutsideRoots},
		{"上跳片段", root + "/../app-a", ErrTraversal},
		{"符号链接", symlink, ErrSymlink},
		{"不存在", filepath.Join(root, "missing"), ErrNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := guard.Validate(tc.path)
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("期望通过，实际报错: %v", err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("期望 %v，实际 %v", tc.wantErr, err)
			}
		})
	}
}

func TestGuardRejectsRootPrefixCollision(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "vol1")
	sibling := filepath.Join(base, "vol1-evil")

	for _, dir := range []string{root, sibling} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}

	guard := Guard{Roots: []string{root}}
	if err := guard.Validate(sibling); !errors.Is(err, ErrOutsideRoots) {
		t.Fatalf("前缀相同但不同目录必须拒绝，实际: %v", err)
	}
}

func TestSanitize(t *testing.T) {
	cases := map[string]string{
		"u-fanctl":         "u-fanctl",
		"trim.text-editor": "trim.text-editor",
		"a/b c":            "a-b-c",
		"":                 "item",
		"///":              "item",
	}
	for in, want := range cases {
		if got := sanitize(in); got != want {
			t.Fatalf("sanitize(%q) = %q, 期望 %q", in, got, want)
		}
	}
}
