// Package ipcheck evaluates the public IP: ASN/org, dual-stack geolocation agreement
// between databases, hosting/proxy flags, DNSBL/DTIH reputation, how platforms, AI APIs,
// availability gates and CDNs see IPv4 & IPv6, and DPI symptoms.
package ipcheck

// Service group constants (aligned with IP Region categories).
const (
	GroupPlatforms    = "platforms"
	GroupAI           = "ai"
	GroupAvailability = "availability"
	GroupCDN          = "cdn"
)

// Geo is one geolocation database answer (optionally dual-stack IPv4 + IPv6).
type Geo struct {
	Source    string `json:"source"`
	IP        string `json:"ip,omitempty"`
	Country   string `json:"country,omitempty"`    // ISO 3166-1 alpha-2 (primary / IPv4)
	CountryV6 string `json:"country_v6,omitempty"` // ISO 3166-1 alpha-2 over IPv6
	Region    string `json:"region,omitempty"`
	City      string `json:"city,omitempty"`
	ASN       int    `json:"asn,omitempty"`
	Org       string `json:"org,omitempty"`
	Type      string `json:"type,omitempty"` // hosting, isp, business, ...
	Hosting   *bool  `json:"hosting,omitempty"`
	Proxy     *bool  `json:"proxy,omitempty"`
	VPN       *bool  `json:"vpn,omitempty"`
	Tor       *bool  `json:"tor,omitempty"`
	Abuser    *bool  `json:"abuser,omitempty"`
	Error     string `json:"error,omitempty"`
	ErrorV6   string `json:"error_v6,omitempty"`
}

// Service is the outcome of probing one popular service (with optional IPv6 dual-stack).
type Service struct {
	Name     string  `json:"name"`
	Group    string  `json:"group,omitempty"` // platforms, ai, availability, cdn
	Status   string  `json:"status"`          // ok, blocked, unsupported, captcha, error
	Region   string  `json:"region,omitempty"`
	Detail   string  `json:"detail,omitempty"`
	Edge     string  `json:"edge,omitempty"` // CDN IATA / edge node (IPv4)
	Ms       float64 `json:"ms,omitempty"`
	StatusV6 string  `json:"status_v6,omitempty"` // ok, blocked, unsupported, captcha, error
	RegionV6 string  `json:"region_v6,omitempty"`
	DetailV6 string  `json:"detail_v6,omitempty"`
	EdgeV6   string  `json:"edge_v6,omitempty"` // CDN IATA / edge node (IPv6)
	MsV6     float64 `json:"ms_v6,omitempty"`
}

// AttentionItem highlights a region mismatch, block, captcha, or restriction.
type AttentionItem struct {
	Service   string `json:"service"`
	Group     string `json:"group"`
	IPVersion string `json:"ip_version"` // "v4", "v6", "both", "proxy"
	Kind      string `json:"kind"`       // mismatch, blocked, unsupported, captcha
	Detail    string `json:"detail"`
}

// DNSBLHit is a positive listing.
type DNSBLHit struct {
	Zone   string `json:"zone"`
	Answer string `json:"answer"`
	Major  bool   `json:"major"`
}

// DNSBL summarizes blacklist lookups.
type DNSBL struct {
	Checked int        `json:"checked"`
	Listed  []DNSBLHit `json:"listed"`
	Refused []string   `json:"refused,omitempty"` // zones that refused our resolver (e.g. Spamhaus via public DNS)
	Errors  int        `json:"errors"`
}

// DTIH summarizes Kinetio DTIH (dtih.kinetio.cc) reputation for the IP, its /24, and its ASN.
type DTIH struct {
	TotalEntries  int            `json:"total_entries,omitempty"`
	Listed        bool           `json:"listed"`
	MatchNetwork  string         `json:"match_network,omitempty"`
	MatchRung     string         `json:"match_rung,omitempty"`
	AttackTypes   []string       `json:"attack_types,omitempty"`
	Subnet24      string         `json:"subnet24,omitempty"`
	Subnet24Hits  int            `json:"subnet24_hits,omitempty"`
	Subnet24Types map[string]int `json:"subnet24_types,omitempty"`
	ASN           int            `json:"asn,omitempty"`
	ASNPrefixes   int            `json:"asn_prefixes,omitempty"`
	ASNHits       int            `json:"asn_hits,omitempty"`
	ASNTypes      map[string]int `json:"asn_types,omitempty"`
	ASNSample     []string       `json:"asn_sample,omitempty"`
	Error         string         `json:"error,omitempty"`
}

// DPIProbe is a single DPI/censorship probe.
type DPIProbe struct {
	Name   string  `json:"name"`
	Target string  `json:"target"`
	Kind   string  `json:"kind"`   // tcp16, sni, http
	Status string  `json:"status"` // ok, blocked, throttled, error
	Bytes  int64   `json:"bytes,omitempty"`
	Detail string  `json:"detail,omitempty"`
	Ms     float64 `json:"ms,omitempty"`
}

// DPI is the censorship / DPI section.
type DPI struct {
	Reason  string     `json:"reason"` // why it ran: ru-ip, flag
	Probes  []DPIProbe `json:"probes"`
	Verdict string     `json:"verdict"` // none, tcp16-freeze, sni-filter, mixed
	Blocked int        `json:"blocked"`
	Total   int        `json:"total"`
}

// Result is the combined IP cleanliness & IP Region section.
type Result struct {
	IPv4              string          `json:"ipv4,omitempty"`
	IPv6              string          `json:"ipv6,omitempty"`
	DualStack         bool            `json:"dual_stack,omitempty"`
	ProxyUsed         string          `json:"proxy_used,omitempty"`
	ASN               int             `json:"asn,omitempty"`
	Org               string          `json:"org,omitempty"`
	RDNS              string          `json:"rdns,omitempty"`
	Country           string          `json:"country,omitempty"`      // consensus of geo databases & platforms
	CountryName       string          `json:"country_name,omitempty"` // human country name
	PlatformConsensus string          `json:"platform_consensus,omitempty"`
	Countries         map[string]int  `json:"countries,omitempty"`
	GeoAgreement      int             `json:"geo_agreement,omitempty"`
	GeoTotal          int             `json:"geo_total,omitempty"`
	Mismatch          bool            `json:"geo_mismatch"`
	Hosting           bool            `json:"hosting"`
	Flags             []string        `json:"flags,omitempty"` // proxy, vpn, tor, abuser
	Geo               []Geo           `json:"geo"`
	Services          []Service       `json:"services"`
	Attention         []AttentionItem `json:"attention,omitempty"`
	DNSBL             *DNSBL          `json:"dnsbl,omitempty"`
	DTIH              *DTIH           `json:"dtih,omitempty"`
	DPI               *DPI            `json:"dpi,omitempty"`
	Score             int             `json:"score"`
	ChecksAnswered    int             `json:"checks_answered,omitempty"`
	ChecksTotal       int             `json:"checks_total,omitempty"`
	CoveragePct       float64         `json:"coverage_pct,omitempty"`
	Confidence        string          `json:"confidence,omitempty"` // high, partial, insufficient
	Notes             []string        `json:"notes,omitempty"`
}
