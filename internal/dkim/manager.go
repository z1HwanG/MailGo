package dkim

import (
	"fmt"
	"strings"
	"sync"
)

// Manager resolves a signing key per sender domain, falling back to the static signer.
type Manager struct {
	fallback *Signer
	load     func(domain string) (selector, pemText string, err error)

	mu    sync.RWMutex
	cache map[string]*Signer
	epoch map[string]uint64
}

// NewManager builds a domain-aware signer. load may be nil when only the static key is used.
func NewManager(fallback *Signer, load func(domain string) (string, string, error)) *Manager {
	return &Manager{fallback: fallback, load: load, cache: map[string]*Signer{}, epoch: map[string]uint64{}}
}

func (m *Manager) signerFor(domain string) *Signer {
	if m == nil || m.load == nil || domain == "" {
		return nil
	}
	m.mu.RLock()
	s, ok := m.cache[domain]
	gen := m.epoch[domain]
	m.mu.RUnlock()
	if ok {
		return s
	}
	selector, pemText, err := m.load(domain)
	if err != nil || strings.TrimSpace(pemText) == "" {
		return nil
	}
	if selector == "" {
		selector = "mailgo"
	}
	s, err = signerFromPEM(pemText, domain, selector)
	if err != nil {
		return nil
	}
	m.mu.Lock()
	if m.epoch[domain] == gen {
		m.cache[domain] = s
	}
	m.mu.Unlock()
	return s
}

func signerFromPEM(pemText, domain, selector string) (*Signer, error) {
	key, err := parsePrivateKeyPEM([]byte(pemText))
	if err != nil {
		return nil, err
	}
	return &Signer{key: key, Domain: domain, Selector: selector}, nil
}

// Sign signs raw with the key stored for fromDomain, or the static fallback when it matches.
func (m *Manager) Sign(raw []byte, fromDomain string) ([]byte, error) {
	if m == nil {
		return raw, nil
	}
	domain := strings.ToLower(strings.TrimSpace(fromDomain))
	if s := m.signerFor(domain); s != nil {
		return s.Sign(raw, domain)
	}
	if m.fallback != nil && (m.fallback.Domain == "" || strings.EqualFold(m.fallback.Domain, domain)) {
		return m.fallback.Sign(raw, domain)
	}
	return raw, nil
}

// PublicKeyFor returns the selector and DKIM TXT value currently used for a domain.
func (m *Manager) PublicKeyFor(domain string) (selector, txt string, err error) {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if m != nil && m.load != nil {
		selector, pemText, lerr := m.load(domain)
		if lerr == nil && strings.TrimSpace(pemText) != "" {
			if selector == "" {
				selector = "mailgo"
			}
			txt, perr := PublicKeyFromPEM(pemText)
			return selector, txt, perr
		}
	}
	if m != nil && m.fallback != nil && (m.fallback.Domain == "" || strings.EqualFold(m.fallback.Domain, domain)) {
		if m.fallback.pubTXT == "" {
			return "", "", fmt.Errorf("静态 DKIM 密钥不可用")
		}
		return m.fallback.Selector, m.fallback.pubTXT, nil
	}
	return "", "", fmt.Errorf("该域名尚未生成 DKIM 密钥")
}

// Invalidate drops a cached signing key after it is rotated.
func (m *Manager) Invalidate(domain string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	delete(m.cache, strings.ToLower(strings.TrimSpace(domain)))
	if m.epoch == nil {
		m.epoch = map[string]uint64{}
	}
	m.epoch[strings.ToLower(strings.TrimSpace(domain))]++
	m.mu.Unlock()
}

// HasKeys reports whether any static or per-domain DKIM key can be resolved.
func (m *Manager) HasKeys() bool {
	if m == nil {
		return false
	}
	return m.fallback != nil || m.load != nil
}
