package bt

import (
	"encoding/binary"
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

// hciSock 是綁在某個 hci 設備上的原始 HCI socket：讀得到事件和兩個方向 ACL 資料的副本（附方向），也能送封包。
// 從這裡送的 ACL 封包核心不會記帳，一定要照 connparam.go 開頭說的方式補償。
type hciSock struct{ fd int }

const (
	afBluetooth = 31
	btprotoHCI  = 1
	solHCI      = 0
	hciDataDir  = 1 // setsockopt：收到的封包附上方向
	hciFilter   = 2
	hciCmsgDir  = 1
)

func openHCI(dev uint16) (*hciSock, error) {
	fd, err := syscall.Socket(afBluetooth, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, btprotoHCI)
	if err != nil {
		return nil, fmt.Errorf("開原始 HCI socket：%w", err)
	}
	s := &hciSock{fd: fd}
	// struct sockaddr_hci { family, dev, channel }；channel 0 = HCI_CHANNEL_RAW
	sa := [6]byte{afBluetooth, 0}
	binary.LittleEndian.PutUint16(sa[2:], dev)
	if _, _, e := syscall.Syscall(syscall.SYS_BIND, uintptr(fd), uintptr(unsafe.Pointer(&sa[0])), uintptr(len(sa))); e != 0 {
		s.close()
		return nil, fmt.Errorf("綁定 hci%d：%w", dev, e)
	}
	// struct hci_filter { type_mask; event_mask[2]; opcode }：收事件（類型 4）和 ACL 資料（類型 2）
	flt := make([]byte, 16)
	binary.LittleEndian.PutUint32(flt[0:], 1<<4|1<<2)
	binary.LittleEndian.PutUint32(flt[4:], 0xffffffff)
	binary.LittleEndian.PutUint32(flt[8:], 0xffffffff)
	if _, _, e := syscall.Syscall6(syscall.SYS_SETSOCKOPT, uintptr(fd), solHCI, hciFilter,
		uintptr(unsafe.Pointer(&flt[0])), uintptr(len(flt)), 0); e != 0 {
		s.close()
		return nil, fmt.Errorf("設定 HCI 過濾：%w", e)
	}
	if err := syscall.SetsockoptInt(fd, solHCI, hciDataDir, 1); err != nil {
		s.close()
		return nil, fmt.Errorf("設定 HCI 方向資訊：%w", err)
	}
	// 讀取最多等 20ms，讓呼叫者能及時送出排定的封包、檢查 ctx 結束了沒
	tv := syscall.Timeval{Usec: 20000}
	if err := syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &tv); err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

// read 回傳一個封包和它是不是收進來的（不是核心送出的）；逾時時回傳 0 個位元組、沒有錯誤。
func (s *hciSock) read(b []byte) (int, bool, error) {
	oob := make([]byte, syscall.CmsgSpace(4))
	n, oobn, _, _, err := syscall.Recvmsg(s.fd, b, oob, 0)
	if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EINTR) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("讀 HCI：%w", err)
	}
	incoming := true
	if msgs, err := syscall.ParseSocketControlMessage(oob[:oobn]); err == nil {
		for _, m := range msgs {
			if m.Header.Level == solHCI && m.Header.Type == hciCmsgDir && len(m.Data) >= 4 {
				incoming = binary.LittleEndian.Uint32(m.Data) != 0
			}
		}
	}
	return n, incoming, nil
}

func (s *hciSock) write(b []byte) error {
	_, err := syscall.Write(s.fd, b)
	return err
}

func (s *hciSock) close() { syscall.Close(s.fd) }
