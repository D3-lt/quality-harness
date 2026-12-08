//go:build docker

package rowtool_test

import (
	"os"
	"strings"
	"testing"

	"example.org/fixture/rowtool"
)

// One suite over two servers: a slice of fixtures, TestMain to clean up, a t.Run per server and literal t.Runs nested
// inside it, t.Setenv, t.Skip, and value-receiver methods after the tests.

type server struct {
	driver string
	image  string
	ddl    []string
}

var servers = []server{
	{driver: "pg", image: "pg:16", ddl: []string{"create table jars (n serial primary key, label text)"}},
	{driver: "my", image: "my:8", ddl: []string{"create table jars (n int auto_increment primary key, label text)"}},
}

var cleanup []func()

func TestMain(m *testing.M) {
	code := m.Run()
	for _, f := range cleanup {
		f()
	}
	os.Exit(code)
}

func (s server) start(t *testing.T) string {
	t.Helper()
	if v := os.Getenv(s.dsnEnv()); v != "" {
		return v
	}
	t.Skip("no " + s.dsnEnv())
	return ""
}

func TestServersRunTheSamePortsAsTheFile(t *testing.T) {
	for _, s := range servers {
		t.Run(s.driver, func(t *testing.T) {
			dsn := s.start(t)
			t.Setenv("ROWTOOL_DSN", dsn)
			tool := rowtool.Open(dsn)
			t.Run("checks", func(t *testing.T) {
				if err := tool.Check(); err != nil {
					t.Fatal(err)
				}
			})
			t.Run("pages, left, max bytes", func(t *testing.T) {
				for _, max := range []int{1, 10} {
					if len(tool.Page(max)) > max {
						t.Fatal(max)
					}
				}
			})
			t.Run("types", func(t *testing.T) {})
			t.Run("query and where", func(t *testing.T) {
				for _, q := range []string{"label = 'a'", "n > 1"} {
					_ = tool.Where(q)
				}
			})
			t.Run("blob column", func(t *testing.T) {})
			t.Run("read-only by default", func(t *testing.T) {
				if tool.Write("x") == nil {
					t.Fatal("wrote")
				}
			})
			t.Run("write ports", func(t *testing.T) {})
		})
	}
}

func TestServersRefuseAnUnknownDriver(t *testing.T) {
	for _, d := range []string{"", "ora"} {
		if rowtool.Open(d) != nil {
			t.Errorf("%q opened", d)
		}
	}
}

func (s server) key() string { return s.driver + "|" + strings.Join(s.ddl, ";") }

func (s server) dsnEnv() string {
	return "ROWTOOL_" + strings.ToUpper(s.driver) + "_DSN"
}
