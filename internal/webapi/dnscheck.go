package webapi

import (
	"context"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"
)

type dnsResolver interface {
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
	LookupTXT(ctx context.Context, name string) ([]string, error)
	LookupHost(ctx context.Context, host string) ([]string, error)
}

type dnsCheckItem struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Status   string   `json:"status"`
	Expected string   `json:"expected"`
	Found    []string `json:"found"`
	Detail   string   `json:"detail"`
}

func (s *Server) mailHostFor(domain string) string {
	hostname := strings.TrimSuffix(strings.ToLower(s.cfg.Hostname), ".")
	domain = strings.ToLower(domain)
	if hostname == domain || strings.HasSuffix(hostname, "."+domain) {
		return hostname
	}
	return "mail." + domain
}

func normalizeTXT(values []string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.Join(values, "")), ""))
}

func (s *Server) checkDomainDNS(ctx context.Context, domain string) []dnsCheckItem {
	domain = strings.ToLower(strings.TrimSpace(domain))
	mailHost := s.mailHostFor(domain)
	items := make([]dnsCheckItem, 0, 5)

	// MX
	mxItem := dnsCheckItem{Key: "mx", Label: "MX 邮件交换记录", Expected: mailHost + "."}
	mxRecords, err := s.dns.LookupMX(ctx, domain)
	if err != nil || len(mxRecords) == 0 {
		mxItem.Status = "fail"
		mxItem.Detail = "未查询到 MX 记录"
	} else {
		sort.SliceStable(mxRecords, func(i, j int) bool { return mxRecords[i].Pref < mxRecords[j].Pref })
		match := false
		for _, mx := range mxRecords {
			host := strings.TrimSuffix(strings.ToLower(mx.Host), ".")
			mxItem.Found = append(mxItem.Found, mx.Host)
			if host == mailHost {
				match = true
			}
		}
		if match {
			mxItem.Status = "ok"
			mxItem.Detail = "MX 已指向本机邮件主机名"
		} else {
			mxItem.Status = "warn"
			mxItem.Detail = "MX 存在，但未指向 " + mailHost + "，请确认收信是否由本机处理"
		}
	}
	items = append(items, mxItem)

	// A/AAAA for mail host
	aItem := dnsCheckItem{Key: "a", Label: "A / AAAA 主机解析", Expected: mailHost}
	hosts, err := s.dns.LookupHost(ctx, mailHost)
	if err != nil || len(hosts) == 0 {
		aItem.Status = "fail"
		aItem.Detail = "主机名 " + mailHost + " 无法解析，请添加 A 记录指向服务器公网 IP"
	} else {
		aItem.Status = "ok"
		aItem.Found = hosts
		aItem.Detail = "已解析到 " + strings.Join(hosts, ", ") + "（请确认与服务器公网 IP 一致）"
	}
	items = append(items, aItem)

	// SPF
	spfItem := dnsCheckItem{Key: "spf", Label: "SPF 发件授权", Expected: "v=spf1 mx ~all"}
	txts, _ := s.dns.LookupTXT(ctx, domain)
	for _, txt := range txts {
		lower := strings.ToLower(strings.TrimSpace(txt))
		if strings.HasPrefix(lower, "v=spf1") {
			spfItem.Found = append(spfItem.Found, txt)
		}
	}
	if len(spfItem.Found) == 0 {
		spfItem.Status = "fail"
		spfItem.Detail = "未找到 SPF 记录（TXT v=spf1 ...）"
	} else if len(spfItem.Found) > 1 {
		spfItem.Status = "warn"
		spfItem.Detail = "存在多条 SPF 记录，请合并为一条"
	} else {
		lower := strings.ToLower(spfItem.Found[0])
		if strings.Contains(lower, "mx") || strings.Contains(lower, "a:") || strings.Contains(lower, "ip4:") || strings.Contains(lower, "include:") {
			spfItem.Status = "ok"
			spfItem.Detail = "已找到 SPF 记录"
		} else {
			spfItem.Status = "warn"
			spfItem.Detail = "SPF 记录未包含本机发件授权（mx/a/ip4/include）"
		}
	}
	items = append(items, spfItem)

	// DKIM
	dkimItem := dnsCheckItem{Key: "dkim", Label: "DKIM 公钥记录"}
	if s.dkim == nil {
		dkimItem.Status = "fail"
		dkimItem.Detail = "服务器未启用 DKIM 签名"
	} else if selector, expected, derr := s.dkim.PublicKeyFor(domain); derr != nil {
		dkimItem.Status = "fail"
		dkimItem.Detail = derr.Error() + "，请在域名操作中生成 DKIM 密钥"
	} else {
		dkimItem.Expected = expected
		dkimItem.Detail = "查询主机 " + selector + "._domainkey." + domain
		dkimTXT, _ := s.dns.LookupTXT(ctx, selector+"._domainkey."+domain)
		dkimItem.Found = dkimTXT
		if len(dkimTXT) == 0 {
			dkimItem.Status = "fail"
			dkimItem.Detail = "未找到 " + selector + "._domainkey." + domain + " 的 TXT 记录"
		} else if normalizeTXT(dkimTXT) == normalizeTXT([]string{expected}) {
			dkimItem.Status = "ok"
			dkimItem.Detail = "DKIM 公钥与服务器当前私钥匹配"
		} else {
			dkimItem.Status = "warn"
			dkimItem.Detail = "已找到 DKIM 记录，但与当前密钥不一致，请更新为期望值"
		}
	}
	items = append(items, dkimItem)

	// DMARC
	dmarcItem := dnsCheckItem{Key: "dmarc", Label: "DMARC 策略", Expected: "v=DMARC1; p=quarantine; ..."}
	dmarcTXT, _ := s.dns.LookupTXT(ctx, "_dmarc."+domain)
	for _, txt := range dmarcTXT {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(txt)), "v=dmarc1") {
			dmarcItem.Found = append(dmarcItem.Found, txt)
		}
	}
	if len(dmarcItem.Found) == 0 {
		dmarcItem.Status = "fail"
		dmarcItem.Detail = "未找到 _dmarc." + domain + " 的 TXT 记录"
	} else if strings.Contains(strings.ToLower(dmarcItem.Found[0]), "p=none") {
		dmarcItem.Status = "warn"
		dmarcItem.Detail = "DMARC 当前为 p=none（仅监控），稳定后建议改为 quarantine"
	} else {
		dmarcItem.Status = "ok"
		dmarcItem.Detail = "已配置 DMARC 策略"
	}
	items = append(items, dmarcItem)

	return items
}

func (s *Server) adminDNSCheck(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	if domain == "" || strings.ContainsAny(domain, " /\\") || !strings.Contains(domain, ".") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少或无效的 domain 参数"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	items := s.checkDomainDNS(ctx, domain)
	summary := map[string]int{"ok": 0, "warn": 0, "fail": 0}
	for _, it := range items {
		summary[it.Status]++
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"domain": domain, "checked_at": time.Now().Format(time.RFC3339),
		"items": items, "summary": summary,
	})
}
