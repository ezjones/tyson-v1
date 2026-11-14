// Package ptyx opens pseudo-terminals and manages process trees with the
// standard library only (syscall, no cgo).
package ptyx

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"unsafe"
)

func ioctl(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg)); e != 0 {
		return e
	}
	return nil
}

// Open opens a pty pair: /dev/ptmx (O_NOCTTY), unlocked, and its /dev/pts slave.
func Open() (master, slave *os.File, err error) {
	master, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	var unlock int32
	if err = ioctl(master.Fd(), syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)); err != nil {
		master.Close()
		return nil, nil, err
	}
	var n uint32
	if err = ioctl(master.Fd(), syscall.TIOCGPTN, unsafe.Pointer(&n)); err != nil {
		master.Close()
		return nil, nil, err
	}
	slave, err = os.OpenFile("/dev/pts/"+strconv.Itoa(int(n)), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, nil, err
	}
	return master, slave, nil
}

type winsize struct{ Row, Col, X, Y uint16 }

// SetSize sets the window size of a pty end.
func SetSize(f *os.File, rows, cols uint16) error {
	ws := winsize{Row: rows, Col: cols}
	return ioctl(f.Fd(), syscall.TIOCSWINSZ, unsafe.Pointer(&ws))
}

// Size reads the window size of a pty end.
func Size(f *os.File) (rows, cols uint16, err error) {
	var ws winsize
	if err = ioctl(f.Fd(), syscall.TIOCGWINSZ, unsafe.Pointer(&ws)); err != nil {
		return 0, 0, err
	}
	return ws.Row, ws.Col, nil
}

// Start runs cmd with the slave as stdin, stdout and stderr and as its
// controlling terminal, in a new session.
func Start(cmd *exec.Cmd, slave *os.File) error {
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
	cmd.SysProcAttr.Setctty = true
	cmd.SysProcAttr.Ctty = 0
	return cmd.Start()
}

const prSetChildSubreaper = 36

// SetSubreaper makes this process adopt orphaned descendants, so a setsid
// child whose parent died stays in this process's tree.
func SetSubreaper() error {
	if _, _, e := syscall.RawSyscall(syscall.SYS_PRCTL, prSetChildSubreaper, 1, 0); e != 0 {
		return e
	}
	return nil
}
