package store

import (
	"context"
	"testing"
)

// 严格读取必须把存储错误交给后台页面；热路径包装器才允许回退默认值。
func TestIntegrationStrictSettingsErrors(t *testing.T) {
	st := testStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := st.LoadAuthSettingsStrict(ctx); err == nil {
		t.Fatal("LoadAuthSettingsStrict 应返回错误")
	}
	if _, err := st.LoadNotifyStrict(ctx); err == nil {
		t.Fatal("LoadNotifyStrict 应返回错误")
	}
	if _, err := st.LoadAnomalyThresholdsStrict(ctx); err == nil {
		t.Fatal("LoadAnomalyThresholdsStrict 应返回错误")
	}
	if _, err := st.GetQuerySettings(ctx); err == nil {
		t.Fatal("GetQuerySettings 应返回错误")
	}
	if _, err := st.LoadRetention(ctx); err == nil {
		t.Fatal("LoadRetention 应返回错误")
	}

	auth := st.LoadAuthSettings(ctx)
	notify := st.LoadNotify(ctx)
	thresholds := st.LoadAnomalyThresholds(ctx)
	if auth.MaxFailed != DefaultAuthSettings().MaxFailed || auth.LockMinutes != DefaultAuthSettings().LockMinutes {
		t.Fatalf("登录策略热路径应回退默认值，得到 %+v", auth)
	}
	if len(notify.Events) == 0 || notify.Enabled {
		t.Fatalf("通知热路径应回退默认通知，得到 %+v", notify)
	}
	if thresholds != DefaultAnomalyThresholds() {
		t.Fatalf("异常阈值热路径应回退默认值，得到 %+v", thresholds)
	}
}
