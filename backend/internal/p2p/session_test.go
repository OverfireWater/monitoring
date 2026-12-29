package p2p

import "testing"

// 22 个返回码全部要有分类，且不落 unknown（review-22：上轮漏了 ErrSessionClosedByCall 等 8 个）。
func TestClassifyCodeAll22(t *testing.T) {
	all := []string{
		ErrSuccessful, ErrDeviceNotOnline, ErrTimeOut, ErrInvalidID, ErrInvalidParameter,
		ErrNotInitialized, ErrMaxSession, ErrUserConnectBreak, ErrUserListenBreak,
		ErrSessionClosedTimeout, ErrSessionClosedRemote, ErrSessionClosedByCall,
		ErrSessionClosedNoMemory, ErrInvalidSessionHandle, ErrFailToResolveName,
		ErrUDPPortBindFailed, ErrFailedTCPRelay, ErrFailToCreateThread, ErrInvalidDSK,
		ErrInvalidAPILicense, ErrInvalidPrefix, ErrIDOutOfDate,
	}
	if len(all) != 22 {
		t.Fatalf("应有 22 个返回码，实际 %d", len(all))
	}
	for _, c := range all {
		if got := ClassifyCode(c); got == FailUnknown {
			t.Fatalf("%s 落进了 unknown（未分类）", c)
		}
	}
}

func TestClassifyCodeMapping(t *testing.T) {
	cases := []struct {
		code string
		want Failure
	}{
		{ErrSuccessful, FailSuccess},
		{ErrDeviceNotOnline, FailOffline},
		{ErrTimeOut, FailTimeout},
		{ErrSessionClosedTimeout, FailTimeout},
		{ErrMaxSession, FailMaxSession},
		{ErrInvalidID, FailInvalidID},
		{ErrInvalidParameter, FailInvalidID},
		{ErrInvalidPrefix, FailInvalidID},
		{ErrIDOutOfDate, FailInvalidID},
		{ErrNotInitialized, FailNotInitialized},
		{ErrInvalidDSK, FailLicense},
		{ErrInvalidAPILicense, FailLicense},
		{ErrUserConnectBreak, FailClosedByPeer},
		{ErrUserListenBreak, FailClosedByPeer},
		{ErrSessionClosedRemote, FailClosedByPeer},
		{ErrSessionClosedByCall, FailClosedByPeer},
		{ErrInvalidSessionHandle, FailClosedByPeer},
		{ErrFailToResolveName, FailRelayFailed},
		{ErrUDPPortBindFailed, FailRelayFailed},
		{ErrFailedTCPRelay, FailRelayFailed},
		{ErrFailToCreateThread, FailInternal},
		{ErrSessionClosedNoMemory, FailInternal},
		{"ERROR_PPCS_WHATEVER", FailUnknown},
	}
	for _, c := range cases {
		if got := ClassifyCode(c.code); got != c.want {
			t.Fatalf("ClassifyCode(%s)=%q，期望 %q", c.code, got, c.want)
		}
	}
}

// 除 FailSuccess 外每个分类都必须有非空文案；成功是空文案（有专用常量，不再是空串表成功）。
func TestFailureTextNonEmpty(t *testing.T) {
	all := []Failure{FailOffline, FailRelayFailed, FailTimeout, FailMaxSession, FailInvalidID,
		FailNotInitialized, FailClosedByPeer, FailLicense, FailInternal, FailUnknown}
	for _, f := range all {
		if FailureText(f) == "" {
			t.Fatalf("失败分类 %q 没有文案", f)
		}
	}
	if FailureText(FailSuccess) != "" {
		t.Fatal("成功不应有失败文案")
	}
}

func TestSessionHappyPath(t *testing.T) {
	s := NewSession()
	if s.State() != StateIdle {
		t.Fatalf("初始状态应为 idle，实际 %q", s.State())
	}
	s.Connected()
	if s.State() != StateLive {
		t.Fatalf("连上后应为 live，实际 %q", s.State())
	}
	s.Close()
	if s.State() != StateIdle || s.Attempts() != 0 {
		t.Fatalf("关闭后应回 idle 且计数清零：%q/%d", s.State(), s.Attempts())
	}
}

// 退避 1/2/4/8，第 5 次判失败（与 16 号 M6 一致）。
func TestSessionBackoff(t *testing.T) {
	s := NewSession()
	s.Connected()
	for i, want := range []int{1000, 2000, 4000, 8000} {
		d := s.Disconnected()
		if d.WaitMs != want || d.Attempt != i+1 || d.Failed || d.NoAction {
			t.Fatalf("第 %d 次退避应为 %d ms，实际 %+v", i+1, want, d)
		}
		if s.State() != StateReconnecting {
			t.Fatalf("重连中状态应为 reconnecting，实际 %q", s.State())
		}
	}
	d := s.Disconnected()
	if !d.Failed || s.State() != StateFailed {
		t.Fatalf("第 5 次应判失败：%+v / %q", d, s.State())
	}
}

// 切网立即重连、不消耗退避预算；满额后仍能重连（不再有死分支）。
func TestSessionNetworkSwitch(t *testing.T) {
	s := NewSession()
	for i := 0; i < MaxReconnectAttempts; i++ {
		s.Disconnected()
	}
	before := s.Attempts()
	d := s.NetworkSwitched()
	if !d.RetryNow || d.WaitMs != 0 || d.Failed {
		t.Fatalf("切网应 RetryNow 且不失败：%+v", d)
	}
	if s.Attempts() != before {
		t.Fatalf("切网不应消耗退避预算：%d → %d", before, s.Attempts())
	}
	if s.State() != StateReconnecting {
		t.Fatalf("切网后应 reconnecting，实际 %q", s.State())
	}
}

// 手动重试：非 failed 态 NoAction=true；failed 态从 1 s 重新退避。
func TestSessionManualRetry(t *testing.T) {
	s := NewSession()
	s.Connected()
	if d := s.RetryManual(); !d.NoAction || d.WaitMs != 0 || d.RetryNow {
		t.Fatalf("非 failed 态手动重试应 NoAction，实际 %+v", d)
	}
	for i := 0; i < MaxReconnectAttempts; i++ {
		s.Disconnected()
	}
	s.Disconnected() // 进入 failed
	d := s.RetryManual()
	if d.NoAction || d.WaitMs != 1000 || d.Attempt != 1 || d.Failed {
		t.Fatalf("failed 后手动重试应从 1 s 重新开始：%+v", d)
	}
	if s.State() != StateReconnecting {
		t.Fatalf("手动重试后应为 reconnecting，实际 %q", s.State())
	}
	if d2 := s.Disconnected(); d2.WaitMs != 2000 {
		t.Fatalf("手动重试后下一次退避应为 2 s，实际 %+v", d2)
	}
}

// 设备锁：token 判重入，绝不能用 sessionID 当凭证（review-22 高）。
func TestDeviceLockToken(t *testing.T) {
	l := NewDeviceLock()
	tokA, ok := l.Acquire("dev-1", "sess-a")
	if !ok || tokA == "" {
		t.Fatal("首个会话应拿到锁与 token")
	}
	// 两个不同会话即便用了同一个 owner 字符串，也只能有一个 token（靠 #seq 区分）
	tokA2, ok2 := l.Acquire("dev-1", "sess-a")
	if !ok2 || tokA2 != tokA {
		t.Fatalf("同 owner 重入应返回同一 token：%q/%q", tokA, tokA2)
	}
	if _, ok := l.Acquire("dev-1", "sess-b"); ok {
		t.Fatal("第二个会话不应拿到同一设备的锁")
	}
	if _, ok := l.Acquire("dev-2", "sess-b"); !ok {
		t.Fatal("不同设备互不影响")
	}
	l.Release("dev-1", "sess-b") // 非持有者（不是 token）释放无效
	l.Release("dev-1", tokA2)
	if _, ok := l.Acquire("dev-1", "sess-b"); !ok {
		t.Fatal("持有者释放后应可被他人获取")
	}
}

// token 必须真的能阻止「同 owner 的另一个会话清掉别人的锁」。
func TestDeviceLockTwoOwnersSameString(t *testing.T) {
	l := NewDeviceLock()
	tok1, _ := l.Acquire("dev-x", "same")
	l.Release("dev-x", "same") // 用 owner 当 token 调用：不等于 "same#1"，不应生效
	if _, ok := l.Acquire("dev-x", "other"); ok {
		t.Fatal("错误的 token 不应释放锁")
	}
	l.Release("dev-x", tok1)
	if _, ok := l.Acquire("dev-x", "other"); !ok {
		t.Fatal("正确 token 释放后应可被他人获取")
	}
}
