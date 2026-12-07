package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/cloudapp3/vmbench/i18n"
	"github.com/cloudapp3/vmbench/webviewer"
)

// runServeShare runs the lightweight HTTP share card viewer (`vmbench serve-share`)
// so a single vmbench binary can also power bench.bestcheapvps.org.
func runServeShare(args []string) int {
	fs := flag.NewFlagSet("serve-share", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerLangFlag(fs)

	listen := fs.String("listen", "127.0.0.1:8389", i18n.T("cli.flag.serveListen"))
	storeDir := fs.String("store-dir", "./vmbench-shares", i18n.T("cli.flag.serveStoreDir"))
	publicURL := fs.String("public-url", "https://bench.bestcheapvps.org", i18n.T("cli.flag.servePublicURL"))
	installPath := fs.String("install-script", "", i18n.T("cli.flag.serveInstallScript"))
	vpsHub := fs.String("vpshub-url", "https://vpshub.bestcheapvps.org", i18n.T("cli.flag.serveVPSHubURL"))
	ipHub := fs.String("iphub-url", "https://ip.bestcheapvps.org", i18n.T("cli.flag.serveIPHubURL"))

	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: vmbench serve-share [flags]\n\n"+i18n.T("cli.usage.serveShareDetail"))
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			fs.SetOutput(os.Stdout)
			fs.Usage()
			return 0
		}
		fs.SetOutput(os.Stderr)
		fmt.Fprintln(os.Stderr, err)
		fs.Usage()
		return 2
	}

	var scriptBytes []byte
	if *installPath != "" {
		b, err := os.ReadFile(*installPath)
		if err != nil {
			printErr(err)
			return 1
		}
		scriptBytes = b
	}

	srv, err := webviewer.NewServer(webviewer.Config{
		StoreDir:      *storeDir,
		PublicBaseURL: *publicURL,
		VPSHubURL:     *vpsHub,
		IPHubURL:      *ipHub,
		InstallScript: scriptBytes,
	})
	if err != nil {
		printErr(err)
		return 1
	}

	httpServer := &http.Server{
		Addr:              *listen,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	fmt.Fprintf(os.Stderr, "vmbench share viewer listening on %s (public=%s, store=%s)\n", *listen, *publicURL, *storeDir)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		printErr(err)
		return 1
	}
	return 0
}
