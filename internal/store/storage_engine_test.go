package store

import "testing"

func TestParseSnapshotKinds(t *testing.T) {
	if got, err := parseSnapshotKinds("all"); err != nil || got != nil {
		t.Fatalf("all: got=%v err=%v", got, err)
	}
	got, err := parseSnapshotKinds("ip")
	if err != nil || len(got) != 1 {
		t.Fatalf("ip: got=%v err=%v", got, err)
	}
	if _, ok := got["ip"]; !ok {
		t.Fatal("ip 未生效")
	}
	if _, ok := got["app"]; ok {
		t.Fatal("app 不应保留")
	}
	if _, err := parseSnapshotKinds("ip,nope"); err == nil {
		t.Fatal("未知快照类型应报错")
	}
}

func TestStoreSnapshotFilter(t *testing.T) {
	kinds, _ := parseSnapshotKinds("ip")
	s := &Store{snapshotKinds: kinds}
	if !s.storeSnapshot("ip") || s.storeSnapshot("app") || s.storeSnapshot("domain") || s.storeSnapshot("peer") {
		t.Fatalf("快照过滤判断错误: ip=%v app=%v", s.storeSnapshot("ip"), s.storeSnapshot("app"))
	}
	if !(&Store{}).storeSnapshot("peer") {
		t.Fatal("默认应保留全部快照")
	}
}
