package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/MontFerret/api"
	"github.com/MontFerret/wire/client"
)

// probe opens its own binding and returns the application output to the runner.
func probe(endpoint string, output io.Writer) (err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	remote, err := client.New(ctx, strings.TrimPrefix(endpoint, "tcp://"), client.WithInsecure())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, remote.Close()) }()
	result, err := remote.Run(ctx, api.NewSource("survival.fql", "RETURN DEMO::IDENTITY(73)"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, result.Close()) }()
	content, err := result.Collect(ctx)
	if err != nil {
		return err
	}
	if content == nil {
		return fmt.Errorf("probe returned absent content")
	}
	_, err = output.Write(content.Data)
	return err
}
