package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"04_observability_stack_architecture_failure/architecture"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout io.Writer) error {
	f := flag.NewFlagSet("architecture-inspector", flag.ContinueOnError)
	input := f.String("input", "-", "stack YAML file, or - for stdin")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return fmt.Errorf("unexpected arguments; use -input path")
	}
	if *input != "-" {
		file, err := os.Open(*input)
		if err != nil {
			return fmt.Errorf("open stack: %w", err)
		}
		defer file.Close()
		stdin = file
	}
	s, err := architecture.Parse(stdin)
	if err != nil {
		return err
	}
	diagram, err := s.Mermaid()
	if err != nil {
		return err
	}
	_, err = io.WriteString(stdout, diagram)
	return err
}
