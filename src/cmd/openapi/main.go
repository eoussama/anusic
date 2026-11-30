// Command openapi writes the OpenAPI document of the Anusic API, generated
// from the code.
//
//	go run ./src/cmd/openapi -o docs/openapi.json
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/eoussama/anusic/src/internal/api"
)

func main() {
	out := flag.String("o", "", "file to write the document to, instead of standard output")
	release := flag.String("release", "dev", "release of the API, used as the document version")
	server := flag.String("server", "", "base URL of the API, such as http://localhost:8000")
	flag.Parse()

	if err := run(*out, *release, *server); err != nil {
		fmt.Fprintln(os.Stderr, "openapi:", err)
		os.Exit(1)
	}
}

func run(out, release, server string) error {
	opts := api.SpecOptions{Release: release}
	if server != "" {
		opts.Servers = []string{server}
	}

	doc, err := api.OpenAPI(opts)
	if err != nil {
		return err
	}
	doc = append(doc, '\n')

	if out == "" {
		_, err := os.Stdout.Write(doc)
		return err
	}
	return os.WriteFile(out, doc, 0o644)
}
