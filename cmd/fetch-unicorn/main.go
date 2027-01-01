package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/majd/ipatool/v2/internal/sap/unicorn"
)

func main() {
	goos := flag.String("goos", runtime.GOOS, "target GOOS (windows, darwin, linux, linux-musl)")
	goarch := flag.String("goarch", runtime.GOARCH, "target GOARCH (amd64, arm64)")
	outDir := flag.String("out-dir", "", "destination directory for bundled Unicorn library files")
	compressGzip := flag.Bool("gzip", true, "write gzip-compressed .gz bundle alongside executable / app resources")
	timeout := flag.Duration("timeout", 5*time.Minute, "overall download timeout")
	flag.Parse()

	if *outDir == "" {
		fmt.Fprintln(os.Stderr, "fetch-unicorn: -out-dir is required")
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	files, err := unicorn.ExportBundledDir(ctx, *goos, *goarch, *outDir, *compressGzip, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fetch-unicorn: %v\n", err)
		os.Exit(1)
	}
	for _, f := range files {
		info, _ := os.Stat(f)
		var size int64
		if info != nil {
			size = info.Size()
		}
		fmt.Printf("bundled %s (%.2f MB)\n", f, float64(size)/(1024*1024))
	}
}
