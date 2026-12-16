package main

import (
	"crypto/rand"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

//go:embed studio
var studioFiles embed.FS

func runStudio(args []string) error {
	flags := flag.NewFlagSet("dither", flag.ContinueOnError)
	port := flags.Int("port", 0, "local port (default: choose a free port)")
	noBrowser := flags.Bool("no-browser", false, "print the address without opening a browser")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: klip dither [options] [image or video]")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errors.New("invalid studio options")
	}
	if flags.NArg() > 1 {
		return errors.New("open one image or video at a time: klip dither [file]")
	}
	handler, fragment, err := studioHandler(flags.Arg(0))
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return err
	}
	address := "http://" + listener.Addr().String() + "/" + fragment
	fmt.Printf("Dither Studio: %s\nPress Ctrl+C to stop.\n", address)
	if !*noBrowser {
		opener := "xdg-open"
		if runtime.GOOS == "darwin" {
			opener = "open"
		}
		go exec.Command(opener, address).Run()
	}
	server := http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	return server.Serve(listener)
}

func studioHandler(path string) (http.Handler, string, error) {
	files, err := fs.Sub(studioFiles, "studio")
	if err != nil {
		return nil, "", err
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(files))
	fragment := ""
	if path != "" {
		info, err := os.Stat(path)
		if err != nil {
			return nil, "", err
		}
		kind := mime.TypeByExtension(strings.ToLower(filepath.Ext(path)))
		if !info.Mode().IsRegular() || (!strings.HasPrefix(kind, "image/") && !strings.HasPrefix(kind, "video/")) {
			return nil, "", errors.New("choose an image or video file")
		}
		token := rand.Text()
		fragment = "#media=" + token + "&name=" + url.QueryEscape(info.Name())
		if strings.HasPrefix(kind, "video/") {
			fragment += "&video=1"
		}
		mux.HandleFunc("GET /media/"+token, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", kind)
			w.Header().Set("Content-Disposition", "attachment")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
			http.ServeFile(w, r, path)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'")
		mux.ServeHTTP(w, r)
	}), fragment, nil
}
