package audio

import (
	"os/exec"
	"testing"
	"time"
)

// aplay 被 SIGKILL 時，dshare 的聲道綁定要過一會兒才釋放，緊接著開的 aplay 會失敗
// （"destination channel specified in bindings is already used"）。所以先送 SIGTERM 讓它自己關好。
func TestTerminateUsesSigtermFirst(t *testing.T) {
	cmd := exec.Command("sh", "-c", "trap 'exit 7' TERM; while :; do sleep 0.01; done")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // 等 trap 設好
	start := time.Now()
	terminate(cmd, 2*time.Second)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("SIGTERM 之後花了 %v 才結束", d)
	}
	if code := cmd.ProcessState.ExitCode(); code != 7 {
		t.Fatalf("結束碼 = %d，表示不是被 SIGTERM 正常收掉的", code)
	}
}

func TestTerminateFallsBackToKill(t *testing.T) {
	cmd := exec.Command("sh", "-c", "trap '' TERM; while :; do sleep 0.01; done")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	start := time.Now()
	terminate(cmd, 150*time.Millisecond)
	if d := time.Since(start); d < 150*time.Millisecond || d > 2*time.Second {
		t.Fatalf("不理 SIGTERM 的程序應該在寬限期後被強制結束，實際花了 %v", d)
	}
	if cmd.ProcessState == nil || cmd.ProcessState.Exited() {
		t.Fatalf("應該是被訊號結束的：%v", cmd.ProcessState)
	}
}
