// A myfutar egy BKK FUTÁR megállókijelző: helyi webszervert indít, amely a
// kiválasztott megállók indulásait mutatja.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"myfutar/internal/board"
	"myfutar/internal/config"
	"myfutar/internal/futar"
	"myfutar/internal/server"
	"myfutar/internal/settings"
)

func main() {
	dir := flag.String("dir", "", "a config.json mappája (alapból a program mappája)")
	flag.Parse()

	if err := run(*dir); err != nil {
		fmt.Fprintln(os.Stderr, "\nHIBA:", err)
		if ownConsole() {
			// Dupla kattintással indítva az ablak különben azonnal bezárulna.
			fmt.Fprint(os.Stderr, "\nNyomj Entert a kilépéshez...")
			bufio.NewReader(os.Stdin).ReadString('\n')
		}
		os.Exit(1)
	}
}

func run(dir string) error {
	if dir == "" {
		d, err := config.ExeDir()
		if err != nil {
			return err
		}
		dir = d
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}

	webPath := cfg.WebPath()
	if info, err := os.Stat(webPath); err != nil || !info.IsDir() {
		return fmt.Errorf("nem található a felület mappája: %s", webPath)
	}
	store, err := settings.Open(cfg.SettingsPath())
	if err != nil {
		return err
	}

	client := futar.New(cfg.APIKey)
	b := board.New(client, store.Get)
	b.Logf = log.Printf

	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("nem sikerült elindítani a szervert a %s címen (fut már egy másik példány, vagy foglalt a port?): %w", cfg.ListenAddr, err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	lan := lanURLs(port, cfg.ListenAddr)

	handler := server.New(server.Options{
		WebDir:   webPath,
		Settings: store,
		Board:    b,
		Search:   client,
		Deny:     []string{filepath.Join(cfg.BaseDir, config.FileName), cfg.SettingsPath()},
		LANURLs:  lan,
		Logf:     log.Printf,
	})
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	fmt.Println("myfutar elindult. Leállítás: Ctrl+C")
	fmt.Printf("  Monitor:      http://localhost:%d\n", port)
	fmt.Printf("  Beállítások:  http://localhost:%d/settings\n", port)
	for _, u := range lan {
		fmt.Printf("  Hálózatról:   %s/settings\n", u)
	}
	log.Printf("mappa: %s", cfg.BaseDir)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case err := <-errc:
		return fmt.Errorf("a szerver leállt: %w", err)
	case <-ctx.Done():
	}
	log.Print("leállítás...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}

// lanURLs a szerver helyi hálózati címei (privát IPv4). Üres, ha a szerver csak
// helyben figyel (pl. 127.0.0.1) vagy egy konkrét címhez van kötve.
func lanURLs(port int, listenAddr string) []string {
	host, _, _ := net.SplitHostPort(listenAddr)
	if host != "" && host != "0.0.0.0" && host != "::" {
		if ip := net.ParseIP(host); ip != nil && ip.IsPrivate() && ip.To4() != nil {
			return []string{fmt.Sprintf("http://%s:%d", ip, port)}
		}
		return nil
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []string
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok || ipnet.IP.To4() == nil || !ipnet.IP.IsPrivate() {
			continue
		}
		out = append(out, fmt.Sprintf("http://%s:%d", ipnet.IP, port))
	}
	return out
}
