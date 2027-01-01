package materials

import (
	"archive/zip"
	"bytes"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestPublicOnly(t *testing.T) {
	for _, address := range []string{"127.0.0.1", "::1", "169.254.169.254", "::ffff:10.0.0.1", "192.168.0.5", "100.64.0.1", "fc00::1", "64:ff9b::a00:1"} {
		if public(netip.MustParseAddr(address)) {
			t.Fatal(address)
		}
	}
	if !public(netip.MustParseAddr("93.184.216.34")) {
		t.Fatal("public IP blocked")
	}
	for _, link := range []string{"http://example.org", "https://user@example.org", "https://example.org:8080", "https://example.org/?secret=1"} {
		u, _ := url.Parse(link)
		if safeURL(u) {
			t.Fatal(link)
		}
	}
}
func TestExtract(t *testing.T) {
	s, err := pageText([]byte("<nav>Menu</nav><script>bad</script><p>Study <b>this</b></p>"))
	if err != nil || strings.Join(strings.Fields(s), " ") != "Study this" {
		t.Fatal(s)
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, _ := z.Create("word/document.xml")
	f.Write([]byte(`<w:document xmlns:w="test"><w:p><w:t>First </w:t><w:t>rule</w:t></w:p><w:p><w:t>Second</w:t></w:p></w:document>`))
	z.Close()
	s, err = docx(b.Bytes())
	if err != nil || s != "First rule\nSecond\n" {
		t.Fatal(s, err)
	}
	if _, err = docx([]byte("corrupt")); err == nil {
		t.Fatal("bad archive")
	}
}
