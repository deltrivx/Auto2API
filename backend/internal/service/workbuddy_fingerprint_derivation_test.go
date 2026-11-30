package service

import (
	"context"
	"fmt"
	"testing"
)

// memoryFingerprintRegistry 是登记表的内存实现，仅用于测试。
type memoryFingerprintRegistry struct {
	byKey map[string]int64
}

func (m *memoryFingerprintRegistry) ProfileKeyInUse(_ context.Context, profileKey string, accountID int64) (bool, error) {
	owner, ok := m.byKey[profileKey]
	if !ok {
		return false, nil
	}
	return owner != accountID, nil
}

func (m *memoryFingerprintRegistry) Register(_ context.Context, accountID int64, profileKey, _ string, _ int) error {
	m.byKey[profileKey] = accountID
	return nil
}

// TestWorkBuddyFingerprintPerAccountUnique 保证「一个账号一台设备」：
// 不同账号的硬件画像互不重复，同一账号重复调用结果完全一致（持久性）。
func TestWorkBuddyFingerprintPerAccountUnique(t *testing.T) {
	SetWorkBuddyFingerprintRegistry(&memoryFingerprintRegistry{byKey: map[string]int64{}})
	defer SetWorkBuddyFingerprintRegistry(nil)
	workBuddyProfileCache.Range(func(k, _ any) bool { workBuddyProfileCache.Delete(k); return true })

	seen := map[string]int64{}
	for i := 0; i < 200; i++ {
		id := int64(1000 + i)
		uid := fmt.Sprintf("fp-uid-%d", id)
		fp := workBuddyFingerprintForAccountID(id, uid)
		key := workBuddyProfileKey(workBuddyFingerprintProfile{
			OS: fp.OS, Arch: fp.Arch, OSVersion: fp.OSVersion, CPUModel: fp.CPUModel,
			CPUCores: fp.CPUCores, MemorySize: fp.MemorySize / (1024 * 1024 * 1024),
			GPU: fp.GPU, Disk: fp.Disk, Screen: fp.Screen,
		})
		if owner, dup := seen[key]; dup {
			t.Fatalf("账号 %d 与 %d 撞同一台设备: %s", id, owner, key)
		}
		seen[key] = id
		if fp.MAC == "" || fp.Hostname == "" || fp.CPUModel == "" {
			t.Fatalf("账号 %d 指纹缺字段: %+v", id, fp)
		}
		fp2 := workBuddyFingerprintForAccountID(id, uid)
		if fp2.MAC != fp.MAC || fp2.Screen != fp.Screen || fp2.Hostname != fp.Hostname {
			t.Fatalf("账号 %d 重复调用结果不稳定", id)
		}
	}
}

// TestWorkBuddyFingerprintRealism 防止派生表被改出「一眼假」的组合。
func TestWorkBuddyFingerprintRealism(t *testing.T) {
	if issues := ValidateFingerprintRealism(300); len(issues) > 0 {
		t.Fatalf("画像不自洽: %+v", issues[0])
	}
	if issues := FingerprintMacSpecIssue(); len(issues) > 0 {
		t.Fatalf("Mac 规格表非法: %v", issues[0])
	}
	if issues := ValidateDimensionExtras(); len(issues) > 0 {
		t.Fatalf("展示维度非法: %v", issues[0])
	}
}
