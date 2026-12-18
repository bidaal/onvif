package onvif

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bidaal/onvif/media2"
	"github.com/stretchr/testify/assert"
)

func TestDevice_SetDeviceInfoFromScopes(t *testing.T) {
	const (
		name     = "DeviceName"
		hardware = "M9000"
	)
	scopes := []string{
		"onvif://www.onvif.org/Profile/Streaming",
		"onvif://www.onvif.org/SomethingElse/value",
		"onvif://www.onvif.org/name/" + name,
		"onvif://www.onvif.org/hardware/" + hardware,
	}
	device := Device{}
	device.SetDeviceInfoFromScopes(scopes)
	assert.Equal(t, device.info.Name, name)
	assert.Equal(t, device.info.Model, hardware)
}

func TestNewDevice_ResolvesMedia2ViaGetServicesAndSkipsDigestOn400(t *testing.T) {
	var media2Calls atomic.Int32
	var badReqCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body := string(b)
		w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")

		switch {
		case strings.Contains(body, "GetCapabilities"):
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tt="http://www.onvif.org/ver10/schema">
  <s:Body>
    <tds:GetCapabilitiesResponse xmlns:tds="http://www.onvif.org/ver10/device/wsdl">
      <tds:Capabilities>
        <tt:Media><tt:XAddr>http://127.0.0.1/onvif/media_service</tt:XAddr></tt:Media>
      </tds:Capabilities>
    </tds:GetCapabilitiesResponse>
  </s:Body>
</s:Envelope>`))
		case strings.Contains(body, "GetServices"):
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tds="http://www.onvif.org/ver10/device/wsdl">
  <s:Body>
    <tds:GetServicesResponse>
      <tds:Service>
        <tds:Namespace>http://www.onvif.org/ver10/media/wsdl</tds:Namespace>
        <tds:XAddr>http://127.0.0.1/onvif/media_service</tds:XAddr>
      </tds:Service>
      <tds:Service>
        <tds:Namespace>http://www.onvif.org/ver20/media/wsdl</tds:Namespace>
        <tds:XAddr>http://127.0.0.1/onvif/media2_service</tds:XAddr>
      </tds:Service>
    </tds:GetServicesResponse>
  </s:Body>
</s:Envelope>`))
		case r.URL.Path == "/onvif/media2_service" && strings.Contains(body, "GetVideoEncoderConfigurations"):
			if media2Calls.Add(1) == 1 {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><s:Fault/></s:Body></s:Envelope>`))
				badReqCalls.Add(1)
				return
			}
			_, _ = w.Write([]byte(`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tr2="http://www.onvif.org/ver20/media/wsdl"><s:Body><tr2:GetVideoEncoderConfigurationsResponse/></s:Body></s:Envelope>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	assert.NoError(t, err)

	dev, err := NewDevice(DeviceParams{Xaddr: u.Host, Username: "admin", Password: "pw"})
	assert.NoError(t, err)
	assert.Equal(t, "http://"+u.Host+"/onvif/media2_service", dev.GetEndpoint("media2"))

	// HTTP 400 should not trigger SendSoapWithDigest retry (only 1 HTTP request made)
	resp, err := dev.CallMethod(media2.GetVideoEncoderConfigurations{})
	assert.Error(t, err)
	if resp != nil {
		respBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		assert.Contains(t, string(respBody), "Fault")
	}
	assert.Equal(t, int32(1), badReqCalls.Load())
	assert.Equal(t, int32(1), media2Calls.Load())
}

func newTestONVIFHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body := string(b)
		w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")

		switch {
		case strings.Contains(body, "GetCapabilities"):
			// Deliberately return http:// URLs to verify addEndpoint rewrites scheme/host to https://.
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tt="http://www.onvif.org/ver10/schema">
  <s:Body>
    <tds:GetCapabilitiesResponse xmlns:tds="http://www.onvif.org/ver10/device/wsdl">
      <tds:Capabilities>
        <tt:Media><tt:XAddr>http://10.0.0.99/onvif/media_service</tt:XAddr></tt:Media>
        <tt:PTZ><tt:XAddr>http://10.0.0.99/onvif/ptz_service</tt:XAddr></tt:PTZ>
      </tds:Capabilities>
    </tds:GetCapabilitiesResponse>
  </s:Body>
</s:Envelope>`))
		case strings.Contains(body, "GetServices"):
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tds="http://www.onvif.org/ver10/device/wsdl">
  <s:Body>
    <tds:GetServicesResponse>
      <tds:Service>
        <tds:Namespace>http://www.onvif.org/ver20/media/wsdl</tds:Namespace>
        <tds:XAddr>http://10.0.0.99/onvif/media2_service</tds:XAddr>
      </tds:Service>
    </tds:GetServicesResponse>
  </s:Body>
</s:Envelope>`))
		case r.URL.Path == "/onvif/media2_service" && strings.Contains(body, "GetVideoEncoderConfigurations"):
			_, _ = w.Write([]byte(`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tr2="http://www.onvif.org/ver20/media/wsdl"><s:Body><tr2:GetVideoEncoderConfigurationsResponse/></s:Body></s:Envelope>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func TestParseXaddrAndCandidateSchemes(t *testing.T) {
	cases := []struct {
		raw            string
		wantScheme     string
		wantHost       string
		wantPath       string
		wantCandidates []string
	}{
		{"192.168.1.64", "", "192.168.1.64", "/onvif/device_service", []string{"http", "https"}},
		{"192.168.1.64:443", "", "192.168.1.64:443", "/onvif/device_service", []string{"https", "http"}},
		{"192.168.1.64:8443", "", "192.168.1.64:8443", "/onvif/device_service", []string{"https", "http"}},
		{"192.168.1.64:80", "", "192.168.1.64:80", "/onvif/device_service", []string{"http"}},
		{"https://192.168.1.64:443", "https", "192.168.1.64:443", "/onvif/device_service", []string{"https"}},
		{"https://192.168.1.64:443/custom/device", "https", "192.168.1.64:443", "/custom/device", []string{"https"}},
		{"http://192.168.1.64:8080", "http", "192.168.1.64:8080", "/onvif/device_service", []string{"http"}},
	}

	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			scheme, host, path, err := parseXaddr(tc.raw)
			assert.NoError(t, err)
			assert.Equal(t, tc.wantScheme, scheme)
			assert.Equal(t, tc.wantHost, host)
			assert.Equal(t, tc.wantPath, path)
			assert.Equal(t, tc.wantCandidates, candidateSchemes(scheme, host))
		})
	}
}

func TestNewDevice_HTTPSWithInsecureSkipVerifyAndFallback(t *testing.T) {
	srv := httptest.NewTLSServer(newTestONVIFHandler())
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	assert.NoError(t, err)

	// 1. Strict TLS rejects self-signed server cert when InsecureSkipVerify is false.
	_, err = NewDevice(DeviceParams{Xaddr: "https://" + u.Host, Username: "admin", Password: "pw"})
	assert.Error(t, err)

	// 2. Explicit https:// with InsecureSkipVerify succeeds and rewrites http:// service XAddrs to https://.
	dev, err := NewDevice(DeviceParams{
		Xaddr:              "https://" + u.Host,
		Username:           "admin",
		Password:           "pw",
		InsecureSkipVerify: true,
	})
	assert.NoError(t, err)
	assert.Equal(t, "https://"+u.Host+"/onvif/device_service", dev.GetEndpoint("device"))
	assert.Equal(t, "https://"+u.Host+"/onvif/media_service", dev.GetEndpoint("media"))
	assert.Equal(t, "https://"+u.Host+"/onvif/ptz_service", dev.GetEndpoint("ptz"))
	assert.Equal(t, "https://"+u.Host+"/onvif/media2_service", dev.GetEndpoint("media2"))

	resp, err := dev.CallMethod(media2.GetVideoEncoderConfigurations{})
	assert.NoError(t, err)
	if resp != nil {
		resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	}

	// 3. Scheme-less host:port falls back from HTTP to HTTPS automatically.
	devFallback, err := NewDevice(DeviceParams{
		Xaddr:              u.Host,
		Username:           "admin",
		Password:           "pw",
		InsecureSkipVerify: true,
	})
	assert.NoError(t, err)
	assert.Equal(t, "https://"+u.Host+"/onvif/media_service", devFallback.GetEndpoint("media"))
}
