//go:build !linux

package bt

import "errors"

// 原始 HCI socket 只有 Linux 有；在 Mac 上跑單元測試時用這個替身。
type hciSock struct{}

func openHCI(uint16) (*hciSock, error)          { return nil, errors.New("原始 HCI socket 只支援 Linux") }
func (*hciSock) read([]byte) (int, bool, error) { return 0, false, errors.New("不支援") }
func (*hciSock) write([]byte) error             { return errors.New("不支援") }
func (*hciSock) close()                         {}
