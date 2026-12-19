package ipcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// serviceProbe asks one popular service which country it thinks we are in and whether it
// serves us. Endpoints and markers combine verified checks from tested-cli,
// vernette/ipregion, Davoyan/ipregion, and xykt/IPQuality.
type serviceProbe struct {
	name  string
	group string
	full  bool // true = run in --full and --ip/--region; false = also run in --quick
	fn    func(ctx context.Context) Service
}

// ServiceProbes run in quick (full=false) and in --full / --ip (all probes).
var ServiceProbes = []serviceProbe{
	// Platforms (region detection)
	{"Google", GroupPlatforms, false, svcGoogle},
	{"YouTube", GroupPlatforms, false, svcYouTube},
	{"ChatGPT", GroupPlatforms, false, svcChatGPT},
	{"Claude", GroupPlatforms, false, svcClaude},
	{"Netflix", GroupPlatforms, false, svcNetflix},
	{"Spotify", GroupPlatforms, false, svcSpotify},
	{"Reddit", GroupPlatforms, false, svcReddit},
	{"Twitch", GroupPlatforms, true, svcTwitch},
	{"Disney+", GroupPlatforms, true, svcDisneyPlus},
	{"TikTok", GroupPlatforms, true, svcTikTok},
	{"Apple", GroupPlatforms, true, svcApple},
	{"Steam", GroupPlatforms, true, svcSteam},
	{"Microsoft", GroupPlatforms, true, svcMicrosoft},
	{"Ookla", GroupPlatforms, true, svcOokla},
	{"JetBrains", GroupPlatforms, true, svcJetBrains},
	{"PlayStation", GroupPlatforms, true, svcPlayStation},

	// AI services & APIs
	{"Gemini", GroupAI, false, svcGemini},
	{"OpenAI API", GroupAI, false, svcOpenAIAPI},
	{"Anthropic API", GroupAI, true, svcAnthropicAPI},
	{"Grok API", GroupAI, true, svcGrokAPI},
	{"DeepSeek API", GroupAI, true, svcDeepSeekAPI},
	{"Qwen Intl", GroupAI, true, svcQwenIntlAPI},
	{"Qwen CN", GroupAI, true, svcQwenCNAPI},
	{"Kimi Intl", GroupAI, true, svcKimiIntlAPI},
	{"Kimi CN", GroupAI, true, svcKimiCNAPI},
	{"GLM Intl", GroupAI, true, svcGLMIntlAPI},
	{"MiniMax Intl", GroupAI, true, svcMiniMaxIntlAPI},
	{"SiliconFlow", GroupAI, true, svcSiliconFlowAPI},

	// Availability / Captcha / Access gates
	{"Google Search", GroupAvailability, false, svcGoogleSearch},
	{"YouTube Premium", GroupAvailability, true, svcYouTubePremium},
	{"Spotify Signup", GroupAvailability, true, svcSpotifySignup},
	{"Disney+ Access", GroupAvailability, true, svcDisneyPlusAccess},
	{"Reddit Guest", GroupAvailability, true, svcRedditGuest},
	{"Instagram", GroupAvailability, false, svcInstagram},

	// CDN / Edge PoP
	{"Cloudflare", GroupCDN, false, svcCloudflare},
	{"YouTube CDN", GroupCDN, false, svcYouTubeCDN},
	{"Netflix CDN", GroupCDN, true, svcNetflixCDN},
}

func errSvc(name string, err error) Service {
	return Service{Name: name, Status: "error", Detail: shortErr(err)}
}

func shortErr(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "deadline exceeded"), strings.Contains(s, "timeout"):
		return "timeout"
	case strings.Contains(s, "connection reset"):
		return "connection reset"
	case strings.Contains(s, "connection refused"):
		return "connection refused"
	case strings.Contains(s, "no such host"):
		return "DNS: no such host"
	case strings.Contains(s, "network is unreachable"):
		return "unreachable"
	case strings.Contains(s, "EOF"):
		return "connection closed"
	}
	if i := strings.LastIndex(s, ": "); i >= 0 && len(s)-i < 60 {
		return s[i+2:]
	}
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

func regionFrom(re *regexp.Regexp, s string) string {
	m := re.FindStringSubmatch(s)
	if len(m) < 2 {
		return ""
	}
	cc := strings.ToUpper(strings.TrimSpace(m[1]))
	if len(cc) != 2 {
		return ""
	}
	return cc
}

func okRegion(name, region string, r *resp) Service {
	sv := Service{Name: name, Status: "ok", Region: region, Ms: round1(r.Ms)}
	if region == "" {
		sv.Detail = fmt.Sprintf("HTTP %d, region not reported", r.Status)
	}
	return sv
}

// --- Platforms ---

var reGoogleRegion = regexp.MustCompile(`name="region" value="([A-Za-z]{2})"`)

func svcGoogle(ctx context.Context) Service {
	r, err := fetch(ctx, "https://accounts.google.com/v3/signin/identifier?flowName=GlifSetupAndroid", reqOpt{browser: true})
	if err != nil {
		return errSvc("Google", err)
	}
	return okRegion("Google", regionFrom(reGoogleRegion, r.Body), r)
}

func svcYouTube(ctx context.Context) Service {
	r, err := fetch(ctx, "https://www.youtube.com/sw.js_data", reqOpt{})
	if err != nil {
		return errSvc("YouTube", err)
	}
	var v []any
	body := strings.TrimPrefix(strings.TrimSpace(r.Body), ")]}'")
	region := ""
	if json.Unmarshal([]byte(body), &v) == nil {
		region, _ = dig(v, 0, 2, 0, 0, 1).(string)
	}
	sv := okRegion("YouTube", strings.ToUpper(region), r)
	if region == "" && r.Status >= 400 {
		sv.Status, sv.Detail = "blocked", fmt.Sprintf("HTTP %d", r.Status)
	}
	return sv
}

func dig(v any, idx ...int) any {
	for _, i := range idx {
		a, ok := v.([]any)
		if !ok || i >= len(a) {
			return nil
		}
		v = a[i]
	}
	return v
}

var reChatGPT = regexp.MustCompile(`"country":"([A-Za-z]{2})"`)

func svcChatGPT(ctx context.Context) Service {
	r, err := fetch(ctx, "https://ab.chatgpt.com/v1/initialize", reqOpt{
		method:  "POST",
		limit:   16 << 20,
		headers: map[string]string{"Statsig-Api-Key": "client-zUdXdSTygXJdzoE0sWTkP8GKTVsUMF2IRM7ShVO2JAG"},
	})
	if err != nil {
		return errSvc("ChatGPT", err)
	}
	sv := okRegion("ChatGPT", regionFrom(reChatGPT, r.Body), r)
	if r2, err := fetch(ctx, "https://ios.chat.openai.com/", reqOpt{browser: true, limit: 64 << 10}); err == nil {
		low := strings.ToLower(r2.Body)
		switch {
		case strings.Contains(low, "unsupported_country"):
			sv.Status, sv.Detail = "unsupported", "unsupported country"
		case strings.Contains(low, "using a vpn") || strings.Contains(low, "vpn or proxy") || strings.Contains(low, "disable your vpn") || strings.Contains(low, "vpn_detected"):
			sv.Status, sv.Detail = "blocked", "VPN/proxy detected"
		}
	}
	return sv
}

func svcClaude(ctx context.Context) Service {
	r, err := fetch(ctx, "https://claude.ai/api/bootstrap", reqOpt{headers: map[string]string{
		"User-Agent":                "Claude com.anthropic.claude/1.261023.20 (Android 30) Claude/1.261023.20",
		"Anthropic-Client-Platform": "android",
	}})
	if err != nil {
		return errSvc("Claude", err)
	}
	var v struct {
		Statsig struct {
			User struct {
				Country string `json:"country"`
			} `json:"user"`
		} `json:"statsig"`
	}
	_ = json.Unmarshal([]byte(r.Body), &v)
	sv := okRegion("Claude", strings.ToUpper(v.Statsig.User.Country), r)
	if r.Status == 403 || strings.Contains(r.Body, "unavailable_region") || strings.Contains(r.Body, "app-unavailable-in-region") {
		sv.Status, sv.Detail = "unsupported", "not available in region"
	}
	return sv
}

func svcNetflix(ctx context.Context) Service {
	r, err := fetch(ctx, "https://api.fast.com/netflix/speedtest/v2?https=true&token=YXNkZmFzZGxmbnNkYWZoYXNkZmhrYWxm&urlCount=1", reqOpt{})
	if err != nil {
		return errSvc("Netflix", err)
	}
	var v struct {
		Client struct {
			Location struct {
				Country string `json:"country"`
			} `json:"location"`
		} `json:"client"`
		Targets []struct {
			URL string `json:"url"`
		} `json:"targets"`
	}
	_ = json.Unmarshal([]byte(r.Body), &v)
	sv := okRegion("Netflix", strings.ToUpper(v.Client.Location.Country), r)
	if r.Status == 403 {
		sv.Status, sv.Detail = "blocked", "fast.com API 403"
	}
	if len(v.Targets) > 0 {
		if h := hostOf(v.Targets[0].URL); h != "" {
			sv.Detail = "OCA " + h
		}
	}
	if r2, err := fetch(ctx, "https://www.netflix.com/title/81280792", reqOpt{browser: true, limit: 64 << 10}); err == nil && sv.Status == "ok" {
		if r2.Status == 404 {
			sv.Status, sv.Detail = "unsupported", "originals only (licensed title 404)"
		} else if r2.Status == 403 {
			sv.Status, sv.Detail = "blocked", "www.netflix.com 403"
		}
	}
	return sv
}

func hostOf(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	h, _, _ := strings.Cut(u, "/")
	return h
}

func svcSpotify(ctx context.Context) Service {
	r, err := fetch(ctx, "https://spclient.wg.spotify.com/signup/public/v1/account/?validate=1&key=142b583129b2df829de3656f9eb484e6", reqOpt{
		headers: map[string]string{"X-Client-Id": "9a8d2f0ce77a4e248bb71fefcb557637"},
	})
	if err != nil {
		return errSvc("Spotify", err)
	}
	var v struct {
		Status  int    `json:"status"`
		Country string `json:"country"`
		Launch  bool   `json:"is_country_launched"`
	}
	_ = json.Unmarshal([]byte(r.Body), &v)
	sv := okRegion("Spotify", strings.ToUpper(v.Country), r)
	if v.Status == 120 || v.Status == 320 {
		sv.Status, sv.Detail = "unsupported", fmt.Sprintf("signup blocked (status %d)", v.Status)
	}
	return sv
}

var (
	reReddit    = regexp.MustCompile(`country code: ([A-Z]{2})`)
	reRedditGeo = regexp.MustCompile(`"(?i:country(?:_?code))"\s*:\s*"([A-Z]{2})"`)
)

func svcReddit(ctx context.Context) Service {
	r, err := fetch(ctx, "https://www.reddit.com/api/v1/not-found", reqOpt{browser: true})
	if err != nil {
		return errSvc("Reddit", err)
	}
	sv := okRegion("Reddit", regionFrom(reReddit, r.Body), r)
	if r.Status == 403 {
		// Reddit's /api/v1/* WAF often returns 403 even when the main site is reachable
		// in guest mode; verify https://www.reddit.com before marking the IP blocked.
		if r2, err2 := fetch(ctx, "https://www.reddit.com", reqOpt{browser: true, limit: 128 << 10}); err2 == nil && r2.Status < 400 {
			reg := regionFrom(reReddit, r2.Body)
			if reg == "" {
				reg = regionFrom(reRedditGeo, r2.Body)
			}
			sv = okRegion("Reddit", reg, r2)
			if sv.Region == "" {
				sv.Detail = "reachable (guest ok)"
			}
			return sv
		}
		sv.Status, sv.Detail = "blocked", "HTTP 403 (network blocked)"
	}
	if sv.Region == "" && sv.Status == "ok" {
		sv.Detail = "reachable"
	}
	return sv
}

func svcTwitch(ctx context.Context) Service {
	r, err := fetch(ctx, "https://gql.twitch.tv/gql", reqOpt{
		method:  "POST",
		body:    `[{"operationName":"VerifyEmail_CurrentUser","variables":{},"extensions":{"persistedQuery":{"version":1,"sha256Hash":"f9e7dcdf7e99c314c82d8f7f725fab5f99d1df3d7359b53c9ae122deec590198"}}}]`,
		headers: map[string]string{"Client-Id": "kimne78kx3ncx6brgo4mv6wki5h1ko", "Content-Type": "application/json"},
	})
	if err != nil {
		return errSvc("Twitch", err)
	}
	var v []struct {
		Data struct {
			RequestInfo struct {
				CountryCode string `json:"countryCode"`
			} `json:"requestInfo"`
		} `json:"data"`
	}
	_ = json.Unmarshal([]byte(r.Body), &v)
	cc := ""
	if len(v) > 0 {
		cc = v[0].Data.RequestInfo.CountryCode
	}
	return okRegion("Twitch", strings.ToUpper(cc), r)
}

const (
	disneyURL    = "https://disney.api.edge.bamgrid.com/graph/v1/device/graphql"
	disneyAPIKey = "ZGlzbmV5JmFuZHJvaWQmMS4wLjA.bkeb0m230uUhv8qrAXuNu39tbE_mD5EEhM_NAcohjyA"
	disneyQuery  = `{"query":"mutation registerDevice($registerDevice: RegisterDeviceInput!) { registerDevice(registerDevice: $registerDevice) { __typename } }","variables":{"registerDevice":{"applicationRuntime":"android","attributes":{"operatingSystem":"Android","operatingSystemVersion":"13"},"deviceFamily":"android","deviceLanguage":"en","deviceProfile":"phone","devicePlatformId":"android"}},"operationName":"registerDevice"}`
)

func queryDisney(ctx context.Context) (*resp, string, *bool, string, error) {
	r, err := fetch(ctx, disneyURL, reqOpt{
		method: "POST",
		body:   disneyQuery,
		headers: map[string]string{
			"Authorization": "Bearer " + disneyAPIKey,
			"Content-Type":  "application/json",
		},
	})
	if err != nil {
		return nil, "", nil, "", err
	}
	var v struct {
		Extensions struct {
			SDK struct {
				Session struct {
					InSupportedLocation *bool `json:"inSupportedLocation"`
					Location            struct {
						CountryCode string `json:"countryCode"`
					} `json:"location"`
				} `json:"session"`
			} `json:"sdk"`
		} `json:"extensions"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	_ = json.Unmarshal([]byte(r.Body), &v)
	errMsg := ""
	if len(v.Errors) > 0 {
		errMsg = v.Errors[0].Message
	}
	return r, strings.ToUpper(v.Extensions.SDK.Session.Location.CountryCode), v.Extensions.SDK.Session.InSupportedLocation, errMsg, nil
}

func svcDisneyPlus(ctx context.Context) Service {
	r, cc, supported, errMsg, err := queryDisney(ctx)
	if err != nil {
		return errSvc("Disney+", err)
	}
	sv := okRegion("Disney+", cc, r)
	if (supported != nil && !*supported) || strings.Contains(errMsg, "Forbidden location") {
		sv.Status, sv.Detail = "unsupported", "unsupported region"
	}
	return sv
}

func svcTikTok(ctx context.Context) Service {
	r, err := fetch(ctx, "https://www.tiktok.com/api/v1/web-cookie-privacy/config?appId=1988", reqOpt{browser: true})
	if err != nil {
		return errSvc("TikTok", err)
	}
	var v struct {
		Body struct {
			AppProps struct {
				Region string `json:"region"`
			} `json:"appProps"`
		} `json:"body"`
	}
	_ = json.Unmarshal([]byte(r.Body), &v)
	return okRegion("TikTok", strings.ToUpper(v.Body.AppProps.Region), r)
}

func svcApple(ctx context.Context) Service {
	r, err := fetch(ctx, "https://gspe1-ssl.ls.apple.com/pep/gcc", reqOpt{})
	if err != nil {
		return errSvc("Apple", err)
	}
	cc := strings.TrimSpace(r.Body)
	if len(cc) != 2 {
		cc = ""
	}
	return okRegion("Apple", strings.ToUpper(cc), r)
}

var reSteam = regexp.MustCompile(`steamCountry=([A-Za-z]{2})`)

func svcSteam(ctx context.Context) Service {
	r, err := fetch(ctx, "https://store.steampowered.com", reqOpt{limit: 64 << 10})
	if err != nil {
		return errSvc("Steam", err)
	}
	return okRegion("Steam", regionFrom(reSteam, strings.Join(r.Header.Values("Set-Cookie"), ";")), r)
}

var reMS = regexp.MustCompile(`"sRequestCountry":"([A-Za-z]{2})"`)

func svcMicrosoft(ctx context.Context) Service {
	r, err := fetch(ctx, "https://login.live.com", reqOpt{})
	if err != nil {
		return errSvc("Microsoft", err)
	}
	return okRegion("Microsoft", regionFrom(reMS, r.Body), r)
}

func svcOokla(ctx context.Context) Service {
	r, err := fetch(ctx, "https://www.speedtest.net/api/js/config-sdk", reqOpt{})
	if err != nil {
		return errSvc("Ookla", err)
	}
	var v struct {
		Location struct {
			CountryCode string `json:"countryCode"`
		} `json:"location"`
	}
	_ = json.Unmarshal([]byte(r.Body), &v)
	return okRegion("Ookla", strings.ToUpper(v.Location.CountryCode), r)
}

func svcJetBrains(ctx context.Context) Service {
	r, err := fetch(ctx, "https://data.services.jetbrains.com/geo", reqOpt{})
	if err != nil {
		return errSvc("JetBrains", err)
	}
	var v struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal([]byte(r.Body), &v)
	return okRegion("JetBrains", strings.ToUpper(v.Code), r)
}

var rePlayStation = regexp.MustCompile(`country=([A-Za-z]{2})`)

func svcPlayStation(ctx context.Context) Service {
	r, err := fetch(ctx, "https://www.playstation.com", reqOpt{method: "HEAD", noRedir: true})
	if err != nil {
		return errSvc("PlayStation", err)
	}
	return okRegion("PlayStation", regionFrom(rePlayStation, strings.Join(r.Header.Values("Set-Cookie"), ";")), r)
}

// --- AI Services & APIs ---

var reGeminiCC = regexp.MustCompile(`,2,1,200,"([A-Z]{3})"`)

// geminiUnsupported lists countries/territories where Google Gemini blocks access
// (even though gemini.google.com still returns HTTP 200 HTML).
var geminiUnsupported = map[string]bool{
	"RU": true, "BY": true, "CN": true, "HK": true, "MO": true,
	"IR": true, "KP": true, "SY": true, "CU": true, "AF": true,
}

func classifyGemini(r *resp) Service {
	sv := Service{Name: "Gemini", Status: "ok", Ms: round1(r.Ms)}
	cc := ""
	if m := reGeminiCC.FindStringSubmatch(r.Body); len(m) >= 2 {
		cc = Alpha3ToAlpha2(m[1])
	}
	switch {
	case r.Status == 403 || r.Status == 451:
		sv.Status, sv.Detail = "blocked", fmt.Sprintf("HTTP %d", r.Status)
	case r.Status == 429 || r.Status >= 500:
		sv.Status, sv.Detail = "error", fmt.Sprintf("HTTP %d", r.Status)
	case r.Status >= 400:
		sv.Status, sv.Detail = "blocked", fmt.Sprintf("HTTP %d", r.Status)
	case strings.Contains(r.URL, "/faq") || strings.Contains(r.URL, "unsupported"):
		sv.Status, sv.Detail = "unsupported", "redirected to "+r.URL
	case strings.Contains(r.Body, "45631641,null,false"):
		sv.Status, sv.Detail = "unsupported", "not available in region"
	case cc != "" && geminiUnsupported[cc]:
		sv.Status, sv.Detail = "unsupported", fmt.Sprintf("unsupported country (%s)", cc)
	case strings.Contains(r.Body, "45631641,null,true") || strings.Contains(r.Body, "45617354,null,true") ||
		strings.Contains(r.Body, `\"45617354\":true`) || strings.Contains(r.Body, `"45617354":true`):
		sv.Detail = "available"
	default:
		sv.Detail = "reachable"
	}
	return sv
}

func svcGemini(ctx context.Context) Service {
	// gemini.google.com returns ~900 KiB HTML with the alpha-3 geo code near byte ~860 KiB.
	r, err := fetch(ctx, "https://gemini.google.com", reqOpt{browser: true, limit: 2 << 20})
	if err != nil {
		return errSvc("Gemini", err)
	}
	return classifyGemini(r)
}

func apiMarker(ctx context.Context, name, url, marker string) Service {
	r, err := fetch(ctx, url, reqOpt{})
	if err != nil {
		return errSvc(name, err)
	}
	sv := Service{Name: name, Status: "ok", Ms: round1(r.Ms)}
	switch {
	case marker != "" && strings.Contains(r.Body, marker):
		sv.Status, sv.Detail = "unsupported", marker
	case r.Status == 401 || r.Status == 200:
		sv.Detail = fmt.Sprintf("reachable (HTTP %d)", r.Status)
	case r.Status == 403 || r.Status == 451:
		sv.Status, sv.Detail = "blocked", fmt.Sprintf("HTTP %d", r.Status)
	case r.Status == 429 || r.Status >= 500:
		sv.Status, sv.Detail = "error", fmt.Sprintf("HTTP %d", r.Status)
	default:
		sv.Detail = fmt.Sprintf("HTTP %d", r.Status)
	}
	return sv
}

func svcOpenAIAPI(ctx context.Context) Service {
	return apiMarker(ctx, "OpenAI API", "https://api.openai.com/v1/models", "unsupported_country_region_territory")
}

func svcAnthropicAPI(ctx context.Context) Service {
	return apiMarker(ctx, "Anthropic API", "https://api.anthropic.com/v1/models", "Request not allowed")
}

func svcGrokAPI(ctx context.Context) Service {
	return apiMarker(ctx, "Grok API", "https://api.x.ai/v1/models", "not available in your region")
}

func svcDeepSeekAPI(ctx context.Context) Service {
	return apiMarker(ctx, "DeepSeek API", "https://api.deepseek.com/models", "")
}

func svcQwenIntlAPI(ctx context.Context) Service {
	return apiMarker(ctx, "Qwen Intl", "https://dashscope-intl.aliyuncs.com/compatible-mode/v1/models", "")
}

func svcQwenCNAPI(ctx context.Context) Service {
	return apiMarker(ctx, "Qwen CN", "https://dashscope.aliyuncs.com/compatible-mode/v1/models", "")
}

func svcKimiIntlAPI(ctx context.Context) Service {
	return apiMarker(ctx, "Kimi Intl", "https://api.moonshot.ai/v1/models", "")
}

func svcKimiCNAPI(ctx context.Context) Service {
	return apiMarker(ctx, "Kimi CN", "https://api.moonshot.cn/v1/models", "")
}

func svcGLMIntlAPI(ctx context.Context) Service {
	return apiMarker(ctx, "GLM Intl", "https://api.z.ai/api/paas/v4/models", "")
}

func svcMiniMaxIntlAPI(ctx context.Context) Service {
	return apiMarker(ctx, "MiniMax Intl", "https://api.minimax.io/v1/models", "")
}

func svcSiliconFlowAPI(ctx context.Context) Service {
	return apiMarker(ctx, "SiliconFlow", "https://api.siliconflow.cn/v1/models", "")
}

// --- Availability ---

func svcGoogleSearch(ctx context.Context) Service {
	r, err := fetch(ctx, "https://www.google.com/search?q=cats", reqOpt{
		browser: true,
		limit:   256 << 10,
		headers: map[string]string{"Cookie": "SOCS=CAI"},
	})
	if err != nil {
		return errSvc("Google Search", err)
	}
	sv := Service{Name: "Google Search", Status: "ok", Ms: round1(r.Ms), Detail: "no captcha"}
	if strings.Contains(r.URL, "/sorry/") || r.Status == 429 {
		sv.Status, sv.Detail = "captcha", "redirected to /sorry/"
	} else if r.Status >= 400 {
		sv.Status, sv.Detail = "blocked", fmt.Sprintf("HTTP %d", r.Status)
	}
	return sv
}

func svcYouTubePremium(ctx context.Context) Service {
	r, err := fetch(ctx, "https://www.youtube.com/youtubei/v1/browse", reqOpt{
		method:  "POST",
		body:    `{"context":{"client":{"clientName":"MWEB","clientVersion":"2.20261020.00.00","hl":"en","gl":"US"}},"browseId":"SPunlimited"}`,
		headers: map[string]string{"Content-Type": "application/json"},
		limit:   512 << 10,
	})
	if err != nil {
		return errSvc("YouTube Premium", err)
	}
	sv := Service{Name: "YouTube Premium", Status: "unsupported", Ms: round1(r.Ms), Detail: "not available"}
	if strings.Contains(r.Body, "premiumPurchaseButtonRenderer") {
		sv.Status, sv.Detail = "ok", "available"
	} else if r.Status >= 400 {
		sv.Status, sv.Detail = "blocked", fmt.Sprintf("HTTP %d", r.Status)
	}
	return sv
}

func svcSpotifySignup(ctx context.Context) Service {
	r, err := fetch(ctx, "https://spclient.wg.spotify.com/signup/public/v1/account/?validate=1&key=142b583129b2df829de3656f9eb484e6", reqOpt{
		headers: map[string]string{"X-Client-Id": "9a8d2f0ce77a4e248bb71fefcb557637"},
	})
	if err != nil {
		return errSvc("Spotify Signup", err)
	}
	if r.Status >= 400 {
		return Service{Name: "Spotify Signup", Status: "error", Ms: round1(r.Ms), Detail: fmt.Sprintf("HTTP %d", r.Status)}
	}
	var v struct {
		Status int  `json:"status"`
		Launch bool `json:"is_country_launched"`
	}
	if err := json.Unmarshal([]byte(r.Body), &v); err != nil {
		return Service{Name: "Spotify Signup", Status: "error", Ms: round1(r.Ms), Detail: "invalid JSON"}
	}
	sv := Service{Name: "Spotify Signup", Status: "ok", Ms: round1(r.Ms), Detail: "allowed"}
	if v.Status == 120 || v.Status == 320 || !v.Launch {
		sv.Status, sv.Detail = "unsupported", "signup restricted"
	}
	return sv
}

func svcDisneyPlusAccess(ctx context.Context) Service {
	r, _, supported, errMsg, err := queryDisney(ctx)
	if err != nil {
		return errSvc("Disney+ Access", err)
	}
	sv := Service{Name: "Disney+ Access", Status: "ok", Ms: round1(r.Ms), Detail: "available"}
	if (supported != nil && !*supported) || strings.Contains(errMsg, "Forbidden location") {
		sv.Status, sv.Detail = "unsupported", "not available in region"
	}
	return sv
}

func svcRedditGuest(ctx context.Context) Service {
	r, err := fetch(ctx, "https://www.reddit.com", reqOpt{browser: true, limit: 64 << 10})
	if err != nil {
		return errSvc("Reddit Guest", err)
	}
	sv := Service{Name: "Reddit Guest", Status: "ok", Ms: round1(r.Ms), Detail: "allowed"}
	if r.Status == 403 {
		sv.Status, sv.Detail = "blocked", "IP blocked (HTTP 403)"
	} else if r.Status >= 400 {
		sv.Status, sv.Detail = "blocked", fmt.Sprintf("HTTP %d", r.Status)
	}
	return sv
}

func svcInstagram(ctx context.Context) Service {
	r, err := fetch(ctx, "https://www.instagram.com/", reqOpt{browser: true, limit: 512 << 10})
	if err != nil {
		return errSvc("Instagram", err)
	}
	sv := Service{Name: "Instagram", Status: "ok", Ms: round1(r.Ms), Detail: "reachable"}
	switch {
	case r.Status == 429:
		sv.Status, sv.Detail = "captcha", "HTTP 429 (rate limited)"
	case strings.Contains(r.URL, "/challenge") || strings.Contains(r.URL, "/accounts/suspended"):
		sv.Status, sv.Detail = "captcha", "challenge"
	case r.Status >= 400:
		sv.Status, sv.Detail = "blocked", fmt.Sprintf("HTTP %d", r.Status)
	}
	return sv
}

// --- CDN / Edge PoP ---

func svcCloudflare(ctx context.Context) Service {
	r, err := fetch(ctx, "https://speed.cloudflare.com/meta", reqOpt{
		headers: map[string]string{"Referer": "https://speed.cloudflare.com"},
	})
	if err != nil {
		return errSvc("Cloudflare", err)
	}
	var v struct {
		Country string `json:"country"`
		Colo    struct {
			IATA string `json:"iata"`
			CC   string `json:"cca2"`
		} `json:"colo"`
	}
	_ = json.Unmarshal([]byte(r.Body), &v)
	sv := okRegion("Cloudflare", strings.ToUpper(v.Country), r)
	if v.Colo.IATA != "" {
		sv.Edge = v.Colo.IATA
		if v.Colo.CC != "" {
			sv.Edge += " (" + v.Colo.CC + ")"
		}
		sv.Detail = "PoP " + sv.Edge
	}
	if r.Status == 403 {
		sv.Status, sv.Detail = "captcha", "HTTP 403 (challenge)"
	}
	return sv
}

var (
	reYTNode     = regexp.MustCompile(`=> ([a-z0-9-]+)`)
	reGoogleNode = regexp.MustCompile(`^([a-z]{3})[0-9]`)
	reISPNode    = regexp.MustCompile(`^[a-z]+-([a-z]{3})[0-9]`)
)

func svcYouTubeCDN(ctx context.Context) Service {
	r, err := fetch(ctx, "https://redirector.googlevideo.com/report_mapping?di=no", reqOpt{})
	if err != nil {
		return errSvc("YouTube CDN", err)
	}
	m := reYTNode.FindStringSubmatch(r.Body)
	sv := Service{Name: "YouTube CDN", Status: "ok", Ms: round1(r.Ms)}
	if len(m) < 2 {
		sv.Detail = "no node"
		return sv
	}
	node := m[1]
	sv.Edge = node
	switch {
	case reGoogleNode.MatchString(node):
		iata := strings.ToUpper(reGoogleNode.FindStringSubmatch(node)[1])
		sv.Edge = iata + " · " + node
		sv.Detail = "GGC " + sv.Edge
	case reISPNode.MatchString(node):
		iata := strings.ToUpper(reISPNode.FindStringSubmatch(node)[1])
		sv.Edge = iata + " · " + node
		sv.Detail = "ISP " + sv.Edge
	default:
		sv.Detail = "ISP cache " + node
	}
	return sv
}

var reNetflixEdge = regexp.MustCompile(`^https://ipv[46]-([a-z0-9]+-([a-z]{3})[0-9]+[a-z0-9-]*)\.`)

func svcNetflixCDN(ctx context.Context) Service {
	r, err := fetch(ctx, "https://api.fast.com/netflix/speedtest/v2?https=true&token=YXNkZmFzZGxmbnNkYWZoYXNkZmhrYWxm&urlCount=1", reqOpt{})
	if err != nil {
		return errSvc("Netflix CDN", err)
	}
	var v struct {
		Client struct {
			Location struct {
				Country string `json:"country"`
			} `json:"location"`
		} `json:"client"`
		Targets []struct {
			URL string `json:"url"`
		} `json:"targets"`
	}
	_ = json.Unmarshal([]byte(r.Body), &v)
	sv := okRegion("Netflix CDN", strings.ToUpper(v.Client.Location.Country), r)
	if len(v.Targets) > 0 {
		u := v.Targets[0].URL
		if m := reNetflixEdge.FindStringSubmatch(u); len(m) >= 3 {
			sv.Edge = strings.ToUpper(m[2]) + " · " + m[1]
			sv.Detail = "OCA " + sv.Edge
		} else if h := hostOf(u); h != "" {
			sv.Edge = h
			sv.Detail = "OCA " + h
		}
	}
	if r.Status == 403 {
		sv.Status, sv.Detail = "blocked", "HTTP 403"
	}
	return sv
}

func round1(x float64) float64 { return float64(int64(x*10+0.5)) / 10 }
