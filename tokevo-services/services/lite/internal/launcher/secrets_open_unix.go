//go:build unix

package launcher

import "syscall"

const secretOpenFlags = syscall.O_NONBLOCK | syscall.O_NOFOLLOW

const checkPrivateMode = true
