// Command openapi-codegen generates Go client, server, and type code from an OpenAPI spec.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	codegen "github.com/MarkRosemaker/openapi-codegen"
)

func main() {
	wd, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}

	switch err := run(os.Args[1:], wd, os.Stderr); {
	case err == nil, errors.Is(err, flag.ErrHelp):
	default:
		_, _ = fmt.Fprintf(os.Stderr, "openapi-codegen: %v\n", err)

		os.Exit(1)
	}
}

// run generates what the command-line args ask for; wd is the working directory, which names the default package.
func run(args []string, wd string, stderr io.Writer) error {
	dfltPkg, err := defaultPackage(wd)
	if err != nil {
		return err
	}

	fs := flag.NewFlagSet("openapi-codegen", flag.ContinueOnError)
	fs.SetOutput(stderr)

	cfg := codegen.Config{}
	fs.StringVar(&cfg.SpecPath, "spec", "api/openapi.json", "path to OpenAPI spec file")
	fs.StringVar(&cfg.OutputDir, "out", "", "output directory for generated files (default pkg/<package>)")
	fs.StringVar(&cfg.PackageName, "pkg", dfltPkg, "Go package name")
	fs.StringVar(&cfg.UserAgent, "agent", "", "User-Agent string for the generated client")
	fs.BoolVar(&cfg.Client, "client", false, "generate client.gen.go and client.gen_test.go")
	fs.BoolVar(&cfg.Server, "server", false, "generate server.gen.go")
	fs.BoolVar(&cfg.JS, "js", false, "generate api.js")
	fs.BoolVar(&cfg.Fake, "fake", false, "generate a fake of the API for tests: server.gen.go, fake.gen.go and the package <package>test")
	fs.BoolVar(&cfg.Debug, "debug", false, "generate client in debug mode")

	if err := fs.Parse(args); err != nil {
		return err
	}

	if cfg.OutputDir == "" {
		cfg.OutputDir = filepath.Join("pkg", cfg.PackageName)
	}

	if !cfg.Client && !cfg.Server && !cfg.JS {
		fs.Usage()
		return errors.New("either -client, -server, or -js are required")
	}

	if cfg.Fake {
		if cfg.ImportPath, err = importPath(wd, cfg.OutputDir); err != nil {
			return err
		}
	}

	cfg.Types = cfg.Client || cfg.Server || cfg.Fake
	cfg.ClientTest = cfg.Client

	if err := codegen.Generate(cfg); err != nil {
		fs.Usage()
		return err
	}

	return nil
}

// majorVersion is a module path's last element where it is only the major version, as in example.com/api/v2.
var majorVersion = regexp.MustCompile(`^v[0-9]+$`)

// defaultPackage is the package named after the repository: the last element of the module path where wd holds the
// go.mod, as it does when go generate runs from the module's root, and wd's name otherwise. Not wd's name alone, which is
// whatever folder the clone happens to be in: a clone in atelier-main named atelier's events ateliermain:ws-message.
func defaultPackage(wd string) (string, error) {
	name := filepath.Base(wd)

	b, err := os.ReadFile(filepath.Join(wd, "go.mod"))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return "", err
	default:
		if path := modulePath(b); path != "" {
			parts := strings.Split(path, "/")
			if len(parts) > 1 && majorVersion.MatchString(parts[len(parts)-1]) {
				parts = parts[:len(parts)-1]
			}

			name = parts[len(parts)-1]
		}
	}

	return strings.ReplaceAll(strings.ToLower(name), "-", ""), nil
}

// importPath is the import path of the package in dir, below the module whose go.mod is in wd.
func importPath(wd, dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(wd, "go.mod"))
	if err != nil {
		return "", fmt.Errorf("a fake imports the package it fakes, by the module go.mod names: %w", err)
	}

	module := modulePath(b)
	if module == "" {
		return "", errors.New("go.mod names no module")
	}

	return path.Join(module, filepath.ToSlash(dir)), nil
}

// modulePath is the path go.mod's module directive names, or "" where it names none.
func modulePath(gomod []byte) string {
	for line := range strings.Lines(string(gomod)) {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "module" {
			continue
		}

		if path, err := strconv.Unquote(fields[1]); err == nil {
			return path
		}

		return fields[1]
	}

	return ""
}
