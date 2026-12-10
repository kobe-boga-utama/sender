package api

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	"sender/internal/store"
)

func req2(t *testing.T, srv *httptest.Server, key, method, path string, body []byte, hdr map[string]string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
	req.Header.Set("X-Api-Key", key)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func off(m map[string]any) int64 {
	if d, ok := m["details"].(map[string]any); ok {
		return int64(d["offset"].(float64))
	}
	return int64(m["offset"].(float64))
}

// pemutus: mengirim n byte lalu error, meniru koneksi klien yang putus di tengah potongan.
type cutReader struct {
	r io.Reader
	n int
}

func (c *cutReader) Read(p []byte) (int, error) {
	if c.n <= 0 {
		return 0, io.ErrUnexpectedEOF
	}
	if len(p) > c.n {
		p = p[:c.n]
	}
	k, err := c.r.Read(p)
	c.n -= k
	return k, err
}

func TestResumableUpload(t *testing.T) {
	srv, st, key := fileServer(t)
	data := make([]byte, 300_000)
	rand.Read(data)
	sum := sha256.Sum256(data)
	ck := func(b []byte) map[string]string {
		h := sha256.Sum256(b)
		return map[string]string{"Upload-Checksum": "sha256 " + base64.StdEncoding.EncodeToString(h[:])}
	}
	patch := func(id string, at int, b []byte, hdr map[string]string) (int, map[string]any) {
		h := map[string]string{"Upload-Offset": strconv.Itoa(at)}
		for k, v := range hdr {
			h[k] = v
		}
		return req2(t, srv, key, "PATCH", "/api/v1/uploads/"+id, b, h)
	}

	// validasi sesi
	if c, _ := req2(t, srv, key, "POST", "/api/v1/uploads", []byte(`{"name":"a.bin","size":99999999}`), nil); c != 413 {
		t.Fatalf("size besar: %d", c)
	}
	c, u := req2(t, srv, key, "POST", "/api/v1/uploads", []byte(`{"name":"data.pdf","size":300000,"sha256":"`+hex.EncodeToString(sum[:])+`"}`), nil)
	if c != 201 || off(u) != 0 {
		t.Fatalf("create: %d %v", c, u)
	}
	id := u["id"].(string)

	// potongan 1 dengan checksum benar
	if c, m := patch(id, 0, data[:100_000], ck(data[:100_000])); c != 200 || off(m) != 100_000 {
		t.Fatalf("chunk1: %d %v", c, m)
	}
	// offset salah (mis. klien mengira belum terkirim) → 409 + posisi yang benar
	if c, m := patch(id, 0, data[:100_000], nil); c != 409 || off(m) != 100_000 {
		t.Fatalf("offset salah: %d %v", c, m)
	}
	// isi rusak di jalan: checksum tidak cocok → dibuang, offset tetap
	bad := bytes.Clone(data[100_000:200_000])
	bad[10] ^= 0xff
	if c, m := patch(id, 100_000, bad, ck(data[100_000:200_000])); c != 422 || off(m) != 100_000 {
		t.Fatalf("checksum: %d %v", c, m)
	}
	// koneksi putus di tengah potongan
	up, _ := st.GetUpload(t.Context(), id)
	// dengan checksum: potongan setengah jadi dibuang seluruhnya
	h := sha256.Sum256(data[100_000:200_000])
	n, err := st.AppendUpload(t.Context(), up, 100_000, &cutReader{bytes.NewReader(data[100_000:200_000]), 40_000}, h[:])
	if err == nil || n != 100_000 {
		t.Fatalf("putus+checksum: n=%d err=%v", n, err)
	}
	// tanpa checksum: byte yang sudah diterima disimpan, lanjut dari sana
	n, err = st.AppendUpload(t.Context(), up, 100_000, &cutReader{bytes.NewReader(data[100_000:200_000]), 40_000}, nil)
	if err == nil || n != 140_000 {
		t.Fatalf("putus tanpa checksum: n=%d err=%v", n, err)
	}
	if c, m := req2(t, srv, key, "GET", "/api/v1/uploads/"+id, nil, nil); c != 200 || off(m) != 140_000 || m["complete"] != false {
		t.Fatalf("get offset: %d %v", c, m)
	}
	// melebihi ukuran yang didaftarkan
	if c, _ := patch(id, 140_000, append(bytes.Clone(data[140_000:]), 1), nil); c != 413 {
		t.Fatalf("kelebihan: %d", c)
	}
	// sesi milik key lain tidak terlihat
	other, _, _ := st.CreateAPIKey(t.Context(), "lain")
	if c, _ := req2(t, srv, other, "GET", "/api/v1/uploads/"+id, nil, nil); c != 404 {
		t.Fatalf("key lain: %d", c)
	}
	// sisa → selesai, terverifikasi
	c, m := patch(id, 140_000, data[140_000:], ck(data[140_000:]))
	if c != 201 || m["complete"] != true {
		t.Fatalf("selesai: %d %v", c, m)
	}
	f := m["file"].(map[string]any)
	if f["sha256"] != hex.EncodeToString(sum[:]) || f["mime"] != "application/pdf" || f["size"].(float64) != 300_000 {
		t.Fatalf("file: %v", f)
	}
	blob, _ := os.ReadFile(st.BlobPath(&store.File{SHA256: f["sha256"].(string)}))
	if !bytes.Equal(blob, data) {
		t.Fatal("isi blob berbeda")
	}
	// respons terakhir hilang: GET / PATCH ulang tetap memberi file yang sama
	if c, m := req2(t, srv, key, "GET", "/api/v1/uploads/"+id, nil, nil); c != 200 || m["complete"] != true || m["file"].(map[string]any)["id"] != f["id"] {
		t.Fatalf("get selesai: %d %v", c, m)
	}
	if c, m := patch(id, 300_000, nil, nil); c != 201 || m["file"].(map[string]any)["id"] != f["id"] {
		t.Fatalf("patch ulang: %d %v", c, m)
	}

	// sha256 file utuh tidak cocok → ditolak, sesi dihapus
	_, u = req2(t, srv, key, "POST", "/api/v1/uploads", []byte(`{"name":"x.bin","size":10,"sha256":"`+hex.EncodeToString(sum[:])+`"}`), nil)
	if c, _ := patch(u["id"].(string), 0, []byte("0123456789"), nil); c != 422 {
		t.Fatalf("sha file: %d", c)
	}
	if _, err := st.GetUpload(t.Context(), u["id"].(string)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("sesi harus terhapus: %v", err)
	}

	// unggah biasa dengan X-Content-SHA256
	if c, _ := req2(t, srv, key, "POST", "/api/v1/files?name=a.txt", []byte("halo"), map[string]string{"X-Content-SHA256": hex.EncodeToString(sum[:])}); c != 422 {
		t.Fatalf("sha simple: %d", c)
	}
	hh := sha256.Sum256([]byte("halo"))
	if c, _ := req2(t, srv, key, "POST", "/api/v1/files?name=a.txt", []byte("halo"), map[string]string{"X-Content-SHA256": hex.EncodeToString(hh[:])}); c != 201 {
		t.Fatalf("sha simple ok: %d", c)
	}
}
