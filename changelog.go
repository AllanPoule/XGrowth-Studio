package main

// Contrôle de la source « changelog » d'un compte : un fichier local n'est lu
// que dans le dossier choisi par l'exploitant, une URL n'est jointe que sur une
// adresse publique. Le même contrôle sert à l'enregistrement d'une nouvelle
// valeur et à chaque relevé.
//
// Les messages d'erreur vont dans le journal et à l'écran : ils sont fixes,
// sans chemin, sans adresse résolue et sans paramètre d'URL.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	maxChangelogBytes     = 2 << 20
	maxChangelogRedirects = 5
	changelogDialTimeout  = 4 * time.Second // par adresse, pour laisser sa chance à la suivante
)

// changelogError : refus ou panne dont le message peut être affiché tel quel.
type changelogError string

func (e changelogError) Error() string { return string(e) }

const (
	errChangelogForm      = changelogError("une URL http(s), ou un chemin absolu dans le dossier autorisé (--changelog-dir ou XGROWTH_CHANGELOG_DIR)")
	errChangelogNoDir     = changelogError("fichiers locaux désactivés : utilisez une URL http(s) ou configurez --changelog-dir ou XGROWTH_CHANGELOG_DIR")
	errChangelogOutside   = changelogError("le chemin doit se trouver dans le dossier autorisé (--changelog-dir ou XGROWTH_CHANGELOG_DIR), sans « .. »")
	errChangelogFile      = changelogError("fichier introuvable ou illisible dans le dossier autorisé")
	errChangelogRegular   = changelogError("le chemin doit désigner un fichier régulier")
	errChangelogUserinfo  = changelogError("identifiants interdits dans l'URL")
	errChangelogAddr      = changelogError("adresse locale, privée ou réservée refusée")
	errChangelogRedirects = changelogError("trop de redirections")
	errChangelogDNS       = changelogError("nom d'hôte introuvable")
	errChangelogTimeout   = changelogError("délai dépassé")
	errChangelogConn      = changelogError("connexion impossible")
	errChangelogRead      = changelogError("lecture interrompue")
)

// validateChangelog contrôle une source : chemin absolu dans le dossier
// autorisé, sinon URL http(s) publique.
func validateChangelog(loc, dir string) error {
	if filepath.IsAbs(loc) {
		f, _, err := openLocalChangelog(loc, dir)
		if err != nil {
			return err
		}
		return f.Close()
	}
	return validateChangelogURL(loc)
}

// ---------------------------------------------------------------- fichiers locaux

// SetChangelogDir configure le dossier autorisé pour les changelogs locaux.
// Une chaîne vide les désactive ; après une erreur, ils sont désactivés aussi.
// Le dossier doit être séparé du dossier de données du studio.
func (s *Studio) SetChangelogDir(dir string) error {
	s.changelogDir = ""
	if dir = strings.TrimSpace(dir); dir == "" {
		return nil
	}
	unreadable := errors.New("dossier des changelogs introuvable ou illisible")
	root, err := resolveDir(dir)
	if err != nil {
		return unreadable
	}
	data, err := resolveDir(filepath.Dir(s.store.path))
	if err != nil {
		return errors.New("dossier de données illisible, dossier des changelogs non vérifié")
	}
	if dirContains(root, data) || dirContains(data, root) {
		return errors.New("dossier des changelogs refusé : il doit être séparé du dossier de données du studio")
	}
	s.changelogDir = root
	return nil
}

// resolveDir : chemin absolu et sans lien symbolique d'un dossier existant.
func resolveDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	abs, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", errors.New("pas un dossier")
	}
	return abs, nil
}

// dirContains dit si child est parent ou se trouve dessous (chemins résolus).
// La comparaison porte sur les dossiers eux-mêmes, pas sur l'écriture du nom.
func dirContains(parent, child string) bool {
	p, err := os.Stat(parent)
	if err != nil {
		return true // dans le doute, refuser
	}
	for {
		c, err := os.Stat(child)
		if err != nil || os.SameFile(p, c) {
			return true
		}
		up := filepath.Dir(child)
		if up == child {
			return false
		}
		child = up
	}
}

// relInside : chemin de loc relatif à root, si loc est strictement dessous.
func relInside(root, loc string) (string, bool) {
	rel, err := filepath.Rel(root, loc)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return "", false
	}
	return rel, true
}

func localChangelogRel(loc, root string) (string, error) {
	if root == "" {
		return "", errChangelogNoDir
	}
	for _, part := range strings.Split(filepath.ToSlash(loc), "/") {
		if part == ".." {
			return "", errChangelogOutside
		}
	}
	loc = filepath.Clean(loc)
	if rel, ok := relInside(root, loc); ok {
		return rel, nil
	}
	// root est résolu au démarrage : si l'exploitant l'a donné par un lien
	// symbolique, le chemin du compte passe par ce même lien.
	if parent, err := filepath.EvalSymlinks(filepath.Dir(loc)); err == nil {
		if rel, ok := relInside(root, filepath.Join(parent, filepath.Base(loc))); ok {
			return rel, nil
		}
	}
	return "", errChangelogOutside
}

// openLocalChangelog ouvre un fichier régulier du dossier autorisé. os.Root
// refuse tout lien symbolique qui en sort, même remplacé entre-temps.
func openLocalChangelog(loc, dir string) (*os.File, os.FileInfo, error) {
	rel, err := localChangelogRel(loc, dir)
	if err != nil {
		return nil, nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, errChangelogFile
	}
	defer root.Close()
	// O_NONBLOCK : l'ouverture d'un tube nommé attendrait sans limite
	f, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, errChangelogFile
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, errChangelogFile
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, nil, errChangelogRegular
	}
	return f, fi, nil
}

// ---------------------------------------------------------------- URL

var publicIPv6 = netip.MustParsePrefix("2000::/3") // seul espace IPv6 public attribué

// blockedChangelogPrefixes : plages non publiques que netip ne signale pas.
var blockedChangelogPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),        // « ce » réseau (RFC 1122)
	netip.MustParsePrefix("100.64.0.0/10"),    // CGNAT (RFC 6598), dont NetBird et Tailscale
	netip.MustParsePrefix("168.63.129.16/32"), // service interne d'un hébergeur
	netip.MustParsePrefix("192.0.0.0/24"),     // protocoles IETF
	netip.MustParsePrefix("192.0.2.0/24"),     // documentation
	netip.MustParsePrefix("192.88.99.0/24"),   // relais 6to4
	netip.MustParsePrefix("198.18.0.0/15"),    // bancs d'essai
	netip.MustParsePrefix("198.51.100.0/24"),  // documentation
	netip.MustParsePrefix("203.0.113.0/24"),   // documentation
	netip.MustParsePrefix("240.0.0.0/4"),      // réservé
	netip.MustParsePrefix("2001::/23"),        // protocoles IETF, dont Teredo
	netip.MustParsePrefix("2001:db8::/32"),    // documentation
	netip.MustParsePrefix("2002::/16"),        // 6to4
	netip.MustParsePrefix("3fff::/20"),        // documentation
}

// checkChangelogIP n'accepte qu'une adresse publique.
func checkChangelogIP(addr netip.Addr) error {
	addr = addr.Unmap()
	// IsGlobalUnicast écarte aussi l'adresse invalide, nulle, de boucle, de lien
	// local et multicast ; Contains écarte toute adresse IPv6 portant une zone
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || (addr.Is6() && !publicIPv6.Contains(addr)) {
		return errChangelogAddr
	}
	for _, p := range blockedChangelogPrefixes {
		if p.Contains(addr) {
			return errChangelogAddr
		}
	}
	return nil
}

func isBlockedChangelogHostname(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	return h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost")
}

func validateParsedChangelogURL(u *url.URL) error {
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errChangelogForm
	}
	if u.User != nil {
		return errChangelogUserinfo
	}
	host := u.Hostname()
	if isBlockedChangelogHostname(host) {
		return errChangelogAddr
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return checkChangelogIP(addr)
	}
	return nil
}

func validateChangelogURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errChangelogForm
	}
	return validateParsedChangelogURL(u)
}

type ipLookupFunc func(ctx context.Context, network, host string) ([]netip.Addr, error)
type dialContextFunc func(ctx context.Context, network, address string) (net.Conn, error)

// safeChangelogDialContext résout le nom une seule fois, contrôle toutes les
// adresses obtenues, puis se connecte à l'adresse contrôlée (jamais au nom).
func safeChangelogDialContext(lookup ipLookupFunc, dial dialContextFunc) dialContextFunc {
	if lookup == nil {
		lookup = net.DefaultResolver.LookupNetIP
	}
	if dial == nil {
		dial = (&net.Dialer{KeepAlive: 30 * time.Second}).DialContext
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if isBlockedChangelogHostname(host) {
			return nil, errChangelogAddr
		}
		var ips []netip.Addr
		if ip, err := netip.ParseAddr(host); err == nil {
			ips = []netip.Addr{ip}
		} else if ips, err = lookup(ctx, "ip", host); err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, errChangelogDNS
		}
		for _, ip := range ips {
			if err := checkChangelogIP(ip); err != nil {
				return nil, err
			}
		}
		var lastErr error
		for _, ip := range ips {
			dctx, cancel := context.WithTimeout(ctx, changelogDialTimeout)
			conn, err := dial(dctx, network, net.JoinHostPort(ip.Unmap().String(), port))
			cancel()
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		return nil, lastErr
	}
}

func changelogCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxChangelogRedirects {
		return errChangelogRedirects
	}
	return validateParsedChangelogURL(req.URL)
}

func newChangelogHTTPClient(lookup ipLookupFunc, dial dialContextFunc) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil // un proxy résoudrait le nom à notre place, sans contrôle
	tr.DialContext = safeChangelogDialContext(lookup, dial)
	tr.DialTLSContext = nil
	return &http.Client{
		Timeout:       20 * time.Second,
		Transport:     tr,
		CheckRedirect: changelogCheckRedirect,
	}
}

// changelogHTTPClient est dédié aux relevés de changelog (remplacé dans les
// tests). httpClient reste pour GitHub et Reddit, dont l'hôte est fixé ici.
var changelogHTTPClient = newChangelogHTTPClient(nil, nil)

// changelogFetchError réduit une erreur du client HTTP à un message fixe.
func changelogFetchError(err, fallback error) error {
	var known changelogError
	if errors.As(err, &known) {
		return known
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return errChangelogTimeout
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return errChangelogDNS
	}
	return fallback
}

type changelogFetchOpts struct {
	ETag         string
	LastModified string
	ModTime      time.Time
	Size         int64
}

type changelogFetchResult struct {
	Body         []byte
	NotModified  bool
	ETag         string
	LastModified string
	ModTime      time.Time
	Size         int64
}

// fetchChangelogConditional contrôle la source, toujours, puis la lit si elle a changé.
func fetchChangelogConditional(ctx context.Context, loc, dir string, opts changelogFetchOpts) (changelogFetchResult, error) {
	loc = strings.TrimSpace(loc)
	if filepath.IsAbs(loc) {
		f, fi, err := openLocalChangelog(loc, dir)
		if err != nil {
			return changelogFetchResult{}, err
		}
		defer f.Close()
		modTime := fi.ModTime().UTC()
		size := fi.Size()
		if !opts.ModTime.IsZero() && modTime.Equal(opts.ModTime) && size == opts.Size {
			return changelogFetchResult{NotModified: true, ModTime: modTime, Size: size}, nil
		}
		b, err := io.ReadAll(io.LimitReader(f, maxChangelogBytes))
		if err != nil {
			return changelogFetchResult{}, errChangelogRead
		}
		return changelogFetchResult{Body: b, ModTime: modTime, Size: size}, nil
	}
	if err := validateChangelogURL(loc); err != nil {
		return changelogFetchResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", loc, nil)
	if err != nil {
		return changelogFetchResult{}, errChangelogForm
	}
	req.Header.Set("User-Agent", "xgrowth-studio")
	if opts.ETag != "" {
		req.Header.Set("If-None-Match", opts.ETag)
	}
	if opts.LastModified != "" {
		req.Header.Set("If-Modified-Since", opts.LastModified)
	}
	resp, err := changelogHTTPClient.Do(req)
	if err != nil {
		return changelogFetchResult{}, changelogFetchError(err, errChangelogConn)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		res := changelogFetchResult{
			NotModified:  true,
			ETag:         strings.TrimSpace(resp.Header.Get("ETag")),
			LastModified: strings.TrimSpace(resp.Header.Get("Last-Modified")),
		}
		if res.ETag == "" {
			res.ETag = opts.ETag
		}
		if res.LastModified == "" {
			res.LastModified = opts.LastModified
		}
		return res, nil
	}
	if resp.StatusCode >= 300 {
		return changelogFetchResult{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxChangelogBytes))
	if err != nil {
		return changelogFetchResult{}, changelogFetchError(err, errChangelogRead)
	}
	return changelogFetchResult{
		Body:         b,
		ETag:         strings.TrimSpace(resp.Header.Get("ETag")),
		LastModified: strings.TrimSpace(resp.Header.Get("Last-Modified")),
	}, nil
}

// fetchChangelog contrôle la source, toujours, puis la lit.
func fetchChangelog(ctx context.Context, loc, dir string) (string, error) {
	res, err := fetchChangelogConditional(ctx, loc, dir, changelogFetchOpts{})
	if err != nil {
		return "", err
	}
	return string(res.Body), nil
}
