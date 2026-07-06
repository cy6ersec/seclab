package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type IPSource struct {
	Name string
	URL  string
}

type Result struct {
	IP         string
	SourceName string
	Err        error
}

const httpTimeout = 5 * time.Second

func main() {
	sources := []IPSource{
		{Name: "Mullvad Privacy API", URL: "https://mullvad.net"},
		{Name: "Cloudflare icanhazip", URL: "https://icanhazip.com"},
		{Name: "Ipify Engine", URL: "https://api.ipify.org"},
	}

	ctx, cancel := context.WithTimeout(context.Background(), httpTimeout)
	defer cancel()

	dialer := &net.Dialer{
		Resolver: &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
				d := net.Dialer{Timeout: 2 * time.Second}
				return d.DialContext(ctx, "udp", "1.1.1.1:53")
			},
		},
	}

	client := &http.Client{
		Timeout: httpTimeout,
		Transport: &http.Transport{
			DialContext: dialer.DialContext,
		},
	}

	resultChan := make(chan Result, len(sources))
	var wg sync.WaitGroup

	for _, source := range sources {
		wg.Add(1)
		go func(src IPSource) {
			defer wg.Done()
			ip, err := fetchIP(ctx, client, src)
			resultChan <- Result{IP: ip, SourceName: src.Name, Err: err}
		}(source)
	}

	go func() {
		wg.Wait()
		close(resultChan)
	}()

	for res := range resultChan {
		if res.Err == nil {
			fmt.Printf("Ваш внешний IP-адрес: %s (получен через %s)\n", res.IP, res.SourceName)
			notificationTitle := "Better IP Checker"
			notificationBody := fmt.Sprintf("Внешний IP определен: %s\nИсточник: %s", res.IP, res.SourceName)
			exec.Command("notify-send", "-i", "network-wired", notificationTitle, notificationBody).Run()
			cancel()
			return
		}

		if !strings.Contains(res.Err.Error(), "context canceled") {
			fmt.Fprintf(os.Stderr, "[-] %s вернул ошибку: %v\n", res.SourceName, res.Err)
		}
	}

	fmt.Fprintf(os.Stderr, "[!] Achtung: ни один из источников не ответил.\n")
	os.Exit(1)
}

func fetchIP(ctx context.Context, client *http.Client, source IPSource) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "curl/8.0.0")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil {
		return "", err
	}

	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	ipStr := strings.TrimSpace(string(body))
	if net.ParseIP(ipStr) == nil {
		return "", fmt.Errorf("invalid IP format: %q", ipStr)
	}

	return ipStr, nil
}
