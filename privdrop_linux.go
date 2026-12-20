package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

// dropPrivileges: Im Docker-Container startet das Programm als root (nötig mit userns_mode: host, wo das
// Volume einer verschobenen UID gehört). Es gibt dann dem Benutzer SA30_UID Rechte auf den Einstellungsordner
// und wechselt zu ihm. Ohne root oder ohne SA30_UID passiert nichts.
func dropPrivileges(configPath string) {
	uidStr := os.Getenv("SA30_UID")
	if os.Getuid() != 0 || uidStr == "" {
		return
	}
	uid, err := strconv.Atoi(uidStr)
	if err != nil || uid == 0 {
		return
	}
	dir := filepath.Dir(configPath)
	_ = os.MkdirAll(dir, 0o755)
	_ = filepath.Walk(dir, func(p string, _ os.FileInfo, err error) error {
		if err == nil {
			_ = os.Lchown(p, uid, uid)
		}
		return nil
	})
	err = syscall.Setgroups([]int{})
	if err == nil {
		err = syscall.Setgid(uid)
	}
	if err == nil {
		err = syscall.Setuid(uid)
	}
	if err != nil {
		fmt.Printf("[SA30] Warnung: konnte nicht zu Benutzer %d wechseln: %v\n", uid, err)
	}
}
