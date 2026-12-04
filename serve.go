package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
)

func serve(addr, out string) error {
	dir := filepath.Dir(out)
	name := filepath.Base(out)
	fs := http.FileServer(http.Dir(dir))
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/"+name, http.StatusFound)
			return
		}
		fs.ServeHTTP(w, r)
	})
	fmt.Printf("stand: http://%s/%s\n", addr, name)
	return http.ListenAndServe(addr, mux)
}

func serveOrExit(addr, out string) {
	if err := serve(addr, out); err != nil {
		fmt.Fprintln(os.Stderr, "serve:", err)
		os.Exit(1)
	}
}
