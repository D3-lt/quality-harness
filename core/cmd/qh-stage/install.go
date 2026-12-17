package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func localTree() (tree, error) {
	// Read working bytes, using the index for membership and executable bits.
	// A local install never picks up ignored results, bytecode or an extra file.
	const source = ".."
	listing, err := exec.Command("git", "-C", source, "ls-files", "--stage", "-z", "--", "LICENSE", "NOTICE", "plugin/").Output()
	if err != nil {
		return nil, fmt.Errorf("list plugin sources: %w", err)
	}
	repo, err := os.OpenRoot(source)
	if err != nil {
		return nil, err
	}
	defer repo.Close()
	// Keep the plugin boundary even when an indexed directory is replaced
	// with a symlink to another part of the checkout.
	info, err := repo.Lstat("plugin")
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("plugin source is not a directory")
	}
	plugin, err := repo.OpenRoot("plugin")
	if err != nil {
		return nil, err
	}
	defer plugin.Close()
	files := tree{}
	for line := range bytes.SplitSeq(listing, []byte{0}) {
		if len(line) == 0 {
			continue
		}
		meta, name, ok := strings.Cut(string(line), "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 || fields[2] != "0" || (fields[0] != "100644" && fields[0] != "100755") {
			return nil, fmt.Errorf("unsupported or unmerged plugin entry: %q", line)
		}
		mode := os.FileMode(0644)
		if fields[0] == "100755" {
			mode = 0755
		}
		if err := files.add(name, mode, func() ([]byte, error) {
			root, relative := repo, name
			if path, ok := strings.CutPrefix(name, "plugin/"); ok {
				root, relative = plugin, path
			}
			info, err := root.Lstat(relative)
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("not a regular plugin file: %s", name)
			}
			return root.ReadFile(relative)
		}); err != nil {
			return nil, err
		}
	}
	return files, files.launchers()
}

func install(destination, profile string) error {
	dest, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		return fmt.Errorf("choose a new destination, %q already exists or could not be inspected", dest)
	}
	files, err := localTree()
	if err != nil {
		return err
	}
	files, version, err := files.profile(profile)
	if err != nil {
		return err
	}
	if _, ok := files["bin/qh"]; !ok {
		return fmt.Errorf("missing native launcher")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(dest), ".qh-install-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	files[".claude-plugin/bundle.json"] = entry{[]byte(fmt.Sprintf("{\"schema\": \"qh-plugin-bundle-v1\", \"version\": %q}\n", version)), 0644}
	for name, file := range files {
		p := filepath.Join(stage, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(p, file.data, file.mode); err != nil {
			return err
		}
	}
	asset := "qh-" + runtime.GOOS + "-" + runtime.GOARCH
	switch asset {
	case "qh-windows-amd64":
		asset += ".exe"
	case "qh-darwin-amd64", "qh-darwin-arm64", "qh-linux-amd64", "qh-linux-arm64":
	default:
		return fmt.Errorf("unsupported plugin platform: %s", asset)
	}
	binary := filepath.Join(stage, "native", asset)
	if err := os.Mkdir(filepath.Dir(binary), 0755); err != nil {
		return err
	}
	build := exec.Command("go", "build", "-mod=readonly", "-p", "2", "-trimpath", "-ldflags", "-s -w -X main.version="+version, "-o", binary, "./cmd/qh")
	build.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0", "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
	build.Stdout, build.Stderr = os.Stderr, os.Stderr
	if err := build.Run(); err != nil {
		return err
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		return err
	}
	if err := os.WriteFile(binary+".sha256", []byte(fmt.Sprintf("%x\n", sha256.Sum256(data))), 0644); err != nil {
		return err
	}
	if err := os.Rename(stage, dest); err != nil {
		return err
	}
	fmt.Println("Installed quality-harness", version, "in", dest)
	return nil
}
