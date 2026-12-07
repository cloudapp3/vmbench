// Command vmbench-hub runs the standalone share card server for
// bench.bestcheapvps.org (zero external dependencies, reverse-proxy ready).
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/cloudapp3/vmbench/webviewer"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8389", "HTTP listen address")
	storeDir := flag.String("store-dir", "/var/lib/vmbench-hub/reports", "directory for redacted report storage")
	publicURL := flag.String("public-url", "https://bench.bestcheapvps.org", "canonical public base URL")
	installPath := flag.String("install-script", "install.sh", "optional path to local install.sh served at /sh")
	vpsHub := flag.String("vpshub-url", "https://vpshub.bestcheapvps.org", "VPSHub cross-link base URL")
	ipHub := flag.String("iphub-url", "https://ip.bestcheapvps.org", "IP-VPSMarket cross-link base URL")
	mainSite := flag.String("mainsite-url", "https://www.bestcheapvps.org", "VPSMarket main site URL")
	flag.Parse()

	var scriptBytes []byte
	if *installPath != "" {
		if b, err := os.ReadFile(*installPath); err == nil {
			scriptBytes = b
		}
	}

	srv, err := webviewer.NewServer(webviewer.Config{
		StoreDir:      *storeDir,
		PublicBaseURL: *publicURL,
		VPSHubURL:     *vpsHub,
		IPHubURL:      *ipHub,
		MainSiteURL:   *mainSite,
		InstallScript: scriptBytes,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "vmbench-hub init error: %v\n", err)
		os.Exit(1)
	}

	httpServer := &http.Server{
		Addr:              *listen,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("vmbench-hub listening on %s (public=%s, store=%s)", *listen, *publicURL, *storeDir)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("vmbench-hub exited: %v", err)
	}
}
