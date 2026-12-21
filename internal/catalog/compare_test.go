package catalog

import (
	"testing"
)

func gzDoc(t *testing.T, plain string) []byte {
	t.Helper()
	out, err := Gzip([]byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSameBatchIgnoresTimeAndOrder(t *testing.T) {
	a := gzDoc(t, `{"schema_version":1,"generated_at":"2026-12-21T00:00:00Z","kind":"status","ecosystem":"python","rows_total":2,`+
		`"packages":[{"name":"b","status":"adapted","category":"web-network","version":"1"},{"name":"a","status":"pure_python","category":"other","version":""}],"note":"n"}`)
	b := gzDoc(t, `{"schema_version":1,"generated_at":"2026-12-21T01:00:00Z","kind":"status","ecosystem":"python","rows_total":2,`+
		`"packages":[{"name":"a","status":"pure_python","category":"other","version":""},{"name":"b","status":"adapted","category":"web-network","version":"1"}],"note":"n"}`)
	if same, err := SameBatch(PythonStatus, a, b); err != nil || !same {
		t.Fatalf("生成时间不同、条目顺序不同，应当是同一批: %v %v", same, err)
	}
	// 说明文字不同也算同一批：组件写的说明文字与现在的不同，沿用上一批的文件时保留原来的那一句。
	c := gzDoc(t, `{"schema_version":1,"generated_at":"2026-12-21T01:00:00Z","kind":"status","ecosystem":"python","rows_total":2,`+
		`"packages":[{"name":"a","status":"pure_python","category":"other","version":""},{"name":"b","status":"adapted","category":"web-network","version":"1"}],"note":"other"}`)
	if same, err := SameBatch(PythonStatus, a, c); err != nil || !same {
		t.Fatalf("只有说明文字不同，应当是同一批: %v %v", same, err)
	}
}

func TestSameBatchDetectsChanges(t *testing.T) {
	a := gzDoc(t, `{"schema_version":1,"generated_at":"t1","kind":"packages","ecosystem":"python","rows_total":2,`+
		`"packages":[{"name":"a","version":"1"},{"name":"b","version":"2"}],"note":"n"}`)
	// 少一条。
	b := gzDoc(t, `{"schema_version":1,"generated_at":"t2","kind":"packages","ecosystem":"python","rows_total":1,`+
		`"packages":[{"name":"a","version":"1"}],"note":"n"}`)
	if same, err := SameBatch(PythonPackages, a, b); err != nil || same {
		t.Fatalf("少了一条不应当是同一批: %v %v", same, err)
	}
	// 顺序换了是同一批。
	c := gzDoc(t, `{"schema_version":1,"generated_at":"t2","kind":"packages","ecosystem":"python","rows_total":2,`+
		`"packages":[{"name":"b","version":"2"},{"name":"a","version":"1"}],"note":"n"}`)
	if same, err := SameBatch(PythonPackages, a, c); err != nil || !same {
		t.Fatalf("顺序换了应当是同一批: %v %v", same, err)
	}
	// 版本号不同。
	d := gzDoc(t, `{"schema_version":1,"generated_at":"t2","kind":"packages","ecosystem":"python","rows_total":2,`+
		`"packages":[{"name":"a","version":"1"},{"name":"b","version":"3"}],"note":"n"}`)
	if same, err := SameBatch(PythonPackages, a, d); err != nil || same {
		t.Fatalf("版本号不同不应当是同一批: %v %v", same, err)
	}
	// 条数一栏不同也不算同一批。
	e := gzDoc(t, `{"schema_version":1,"generated_at":"t2","kind":"packages","ecosystem":"python","rows_total":3,`+
		`"packages":[{"name":"a","version":"1"},{"name":"b","version":"2"}],"note":"n"}`)
	if same, err := SameBatch(PythonPackages, a, e); err != nil || same {
		t.Fatalf("条数一栏不同不应当是同一批: %v %v", same, err)
	}
}

func TestSameBatchManifestAndJWS(t *testing.T) {
	m1 := []byte(`{"schema_version":1,"updated":"2026-12-21T00:00:00Z","packages":{"a":{"version":"1","download":"https://x/a.tar.gz"}}}`)
	m2 := []byte(`{"schema_version":1,"updated":"2026-12-22T00:00:00Z","packages":{"a":{"version":"1","download":"https://x/a.tar.gz"}}}`)
	m3 := []byte(`{"schema_version":1,"updated":"2026-12-21T00:00:00Z","packages":{"a":{"version":"2","download":"https://x/a.tar.gz"}}}`)
	if same, err := SameBatch(Manifest, m1, m2); err != nil || !same {
		t.Fatalf("manifest.json 只有 updated 变了，应当是同一批: %v %v", same, err)
	}
	if same, err := SameBatch(Manifest, m1, m3); err != nil || same {
		t.Fatalf("manifest.json 里的版本变了，不应当是同一批: %v %v", same, err)
	}
	j1 := []byte(`{"payload":"WyJhIl0=","signatures":[{"signature":"one"}]}`)
	j2 := []byte(`{"payload":"WyJhIl0=","signatures":[{"signature":"two"}]}`)
	j3 := []byte(`{"payload":"WyJiIl0=","signatures":[{"signature":"two"}]}`)
	if same, err := SameBatch(BrewJWS, j1, j2); err != nil || !same {
		t.Fatalf("签名文件只有签名不同，应当是同一批: %v %v", same, err)
	}
	if same, err := SameBatch(BrewJWS, j1, j3); err != nil || same {
		t.Fatalf("签名文件里的配方变了，不应当是同一批: %v %v", same, err)
	}
}

func TestSameBatchNoPrevious(t *testing.T) {
	a := gzDoc(t, `{"schema_version":1,"generated_at":"t1","kind":"status","ecosystem":"python","rows_total":0,"packages":[],"note":"n"}`)
	if same, err := SameBatch(PythonStatus, nil, a); err != nil || same {
		t.Fatalf("上一批里没有这个文件时不应当是同一批: %v %v", same, err)
	}
	if _, err := SameBatch(PythonStatus, []byte("not gzip"), a); err == nil {
		t.Fatal("上一批的文件读不了时应当报错")
	}
}

func TestContentDigestStable(t *testing.T) {
	a := gzDoc(t, `{"schema_version":1,"generated_at":"t1","kind":"packages","ecosystem":"python","rows_total":2,`+
		`"packages":[{"name":"a","version":"1"},{"name":"b","version":"2"}],"note":"n"}`)
	b := gzDoc(t, `{"schema_version":1,"generated_at":"t2","kind":"packages","ecosystem":"python","rows_total":2,`+
		`"packages":[{"name":"b","version":"2"},{"name":"a","version":"1"}],"note":"n"}`)
	da, err := ContentDigest(PythonPackages, a)
	if err != nil {
		t.Fatal(err)
	}
	if len(da) != 64 {
		t.Fatalf("指纹应当是 64 个十六进制字符，得到 %q", da)
	}
	if db, _ := ContentDigest(PythonPackages, b); db != da {
		t.Fatalf("同一批数据的指纹应当相同: %s 对 %s", da, db)
	}
	c := gzDoc(t, `{"schema_version":1,"generated_at":"t2","kind":"packages","ecosystem":"python","rows_total":3,`+
		`"packages":[{"name":"b","version":"2"},{"name":"a","version":"1"},{"name":"c","version":"1"}],"note":"n"}`)
	if db, _ := ContentDigest(PythonPackages, c); db == da {
		t.Fatal("多了一条数据，指纹不应当相同")
	}
	if d, err := ContentDigest(PythonPackages, nil); err != nil || d != "" {
		t.Fatalf("没有内容时指纹为空: %q %v", d, err)
	}
}
