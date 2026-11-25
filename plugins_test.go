package main

import (
	"encoding/json"
	"testing"
)

func TestHandlePluginRequestNotifyPermission(t *testing.T) {
	s := &PluginService{}
	r := &pluginRuntime{manifest: &pluginManifest{}}

	if _, err := s.handlePluginRequest(r, "notify", json.RawMessage(`{"text":"x"}`)); err == nil {
		t.Fatal("未声明 notify 权限应报错")
	}

	r.manifest.Permissions = []string{"notify"}
	res, err := s.handlePluginRequest(r, "notify", json.RawMessage(`{"text":"x","speak":true}`))
	if err != nil {
		t.Fatalf("有权限应成功: %v", err)
	}
	if m, ok := res.(map[string]any); !ok || m["ok"] != true {
		t.Fatalf("result 应为 ok:true, got %v", res)
	}

	if _, err := s.handlePluginRequest(r, "notify", json.RawMessage(`{"text":"  "}`)); err == nil {
		t.Fatal("空 text 应报错")
	}
	if _, err := s.handlePluginRequest(r, "notify", json.RawMessage(`{bad`)); err == nil {
		t.Fatal("非法 JSON 应报错")
	}
	if _, err := s.handlePluginRequest(r, "bogus", nil); err == nil {
		t.Fatal("未知宿主方法应报错")
	}
	if _, err := s.handlePluginRequest(r, "ping", nil); err != nil {
		t.Fatalf("ping 应成功: %v", err)
	}
}

func TestManifestKeepAlive(t *testing.T) {
	var m pluginManifest
	if err := json.Unmarshal([]byte(`{"keepAlive":true}`), &m); err != nil || !m.KeepAlive {
		t.Fatalf("keepAlive 应解析为 true: %v %+v", err, m)
	}
	var m2 pluginManifest
	if err := json.Unmarshal([]byte(`{}`), &m2); err != nil || m2.KeepAlive {
		t.Fatal("缺省 keepAlive 应为 false")
	}
}