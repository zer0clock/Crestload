package engine

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	"crestload/internal/model"
)

// newTransport builds the shared HTTP transport for one run.
func newTransport(cfg model.RunConfig) (*http.Transport, *dnsCache, error) {
	dialer := &net.Dialer{
		Timeout:   cfg.ConnectTimeout(),
		KeepAlive: 30 * time.Second,
	}
	cache := newDNSCache(time.Duration(cfg.HTTP.DNSTTLMS) * time.Millisecond)
	dialContext := dialer.DialContext
	if cache != nil {
		dialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil || net.ParseIP(host) != nil {
				return dialer.DialContext(ctx, network, addr)
			}
			addrs, err := cache.addrs(ctx, host)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, address := range addrs {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(address, port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			if lastErr == nil {
				lastErr = fmt.Errorf("dns: no addresses for %s", host)
			}
			return nil, lastErr
		}
	}

	tlsConfig := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: cfg.HTTP.TLSInsecureSkipVerify,
		ClientSessionCache: tls.NewLRUClientSessionCache(1024),
	}
	if cfg.HTTP.CAFile != "" {
		pem, err := os.ReadFile(cfg.HTTP.CAFile)
		if err != nil {
			return nil, nil, fmt.Errorf("http.ca_file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, nil, fmt.Errorf("http.ca_file: no certificates found")
		}
		tlsConfig.RootCAs = pool
	}
	if cfg.HTTP.CertFile != "" {
		cert, err := tls.LoadX509KeyPair(cfg.HTTP.CertFile, cfg.HTTP.KeyFile)
		if err != nil {
			return nil, nil, fmt.Errorf("http client certificate: %w", err)
		}
		tlsConfig.Certificates = []tls.Certificate{cert}
	}

	transport := &http.Transport{
		DialContext:            dialContext,
		MaxIdleConns:           cfg.HTTP.MaxConnsPerHost * 2,
		MaxIdleConnsPerHost:    cfg.HTTP.MaxConnsPerHost,
		MaxConnsPerHost:        cfg.HTTP.MaxConnsPerHost,
		IdleConnTimeout:        90 * time.Second,
		TLSHandshakeTimeout:    5 * time.Second,
		ExpectContinueTimeout:  1 * time.Second,
		DisableCompression:     cfg.HTTP.DisableCompression,
		ForceAttemptHTTP2:      cfg.HTTP.HTTP2,
		MaxResponseHeaderBytes: 256 << 10,
		TLSClientConfig:        tlsConfig,
	}
	if cfg.HTTP.ProxyURL != "" {
		proxyURL, err := url.Parse(cfg.HTTP.ProxyURL)
		if err != nil {
			return nil, nil, fmt.Errorf("http.proxy_url: %w", err)
		}
		transport.Proxy = http.ProxyURL(proxyURL)
	}
	return transport, cache, nil
}
