package main

// Only the installed Connect in Program Files can write the machine document.
// The command line carries a one-use mapping ID and a digest. The elevated
// reader takes a private copy and repeats validation and revision checks.
import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

const mappingSize = (2 << 20) + 4

var shell32 = syscall.NewLazyDLL("shell32.dll")
var errAdminDenied = errors.New("Speichern abgebrochen. Bitte die Windows-Administratorabfrage bestätigen.")
var errAdminFailed = errors.New("Connect konnte die Systemeinstellungen nicht speichern. Installation und Administratorrechte prüfen.")

func wideString(s string) *uint16 { v, _ := syscall.UTF16PtrFromString(s); return v }
func knownPath(id uintptr) string {
	var buf [260]uint16
	hr, _, _ := shell32.NewProc("SHGetFolderPathW").Call(0, id, 0, 0, uintptr(unsafe.Pointer(&buf[0])))
	if hr != 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}
func machineConfig() string {
	base := knownPath(0x23) // CSIDL_COMMON_APPDATA
	if !filepath.IsAbs(base) {
		return ""
	}
	return filepath.Join(base, "KienzleDoku", "kienzledoku.toml")
}
func machineBinary() string {
	base := knownPath(0x26) // CSIDL_PROGRAM_FILES (x64)
	if !filepath.IsAbs(base) {
		return ""
	}
	return filepath.Join(base, "KienzleDoku Connect", "kienzleconnect.exe")
}
func elevated() bool {
	yes, _, _ := shell32.NewProc("IsUserAnAdmin").Call()
	return yes != 0
}
func needsAdministrator(path string) bool { return path == machineConfig() && !elevated() }
func fixedPaths(path string) bool {
	exe := machineBinary()
	if path == "" || exe == "" || path != machineConfig() {
		return false
	}
	for _, f := range []string{filepath.Dir(exe), exe, filepath.Dir(path), path} {
		a, err := syscall.GetFileAttributes(wideString(f))
		if f == path && err == syscall.ERROR_FILE_NOT_FOUND {
			continue
		}
		if err != nil || a&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return false
		}
	}
	return true
}
func adminWriterAllowed(path string) bool {
	exe, e := os.Executable()
	return e == nil && elevated() && strings.EqualFold(exe, machineBinary()) && fixedPaths(path)
}
func mappingName(id string) *uint16 { return wideString("Local\\KienzleDoku-Connect-" + id) }
func createMapping(id string, data []byte) (syscall.Handle, error) {
	// Owner gets full access and elevated administrators can only read.
	var sd uintptr
	ok, _, _ := syscall.NewLazyDLL("advapi32.dll").NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW").Call(
		uintptr(unsafe.Pointer(wideString("D:P(A;;GA;;;OW)(A;;GR;;;BA)"))), 1, uintptr(unsafe.Pointer(&sd)), 0)
	if ok == 0 {
		return 0, errAdminFailed
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	sa := syscall.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	h, err := syscall.CreateFileMapping(syscall.InvalidHandle, &sa, syscall.PAGE_READWRITE, 0, mappingSize, mappingName(id))
	if err != nil {
		if h != 0 {
			syscall.CloseHandle(h)
		}
		return 0, errAdminFailed
	}
	ptr, err := syscall.MapViewOfFile(h, syscall.FILE_MAP_WRITE, 0, 0, mappingSize)
	if err != nil {
		syscall.CloseHandle(h)
		return 0, errAdminFailed
	}
	defer syscall.UnmapViewOfFile(ptr)
	dst := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), mappingSize)
	binary.LittleEndian.PutUint32(dst, uint32(len(data)))
	copy(dst[4:], data)
	return h, nil
}
func elevatedCommit(id, digest string) int {
	path := machineConfig()
	if len(id) != 64 || len(digest) != 64 || !adminWriterAllowed(path) {
		return 1
	}
	if _, err := hex.DecodeString(id); err != nil {
		return 1
	}
	handle, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("OpenFileMappingW").Call(syscall.FILE_MAP_READ, 0, uintptr(unsafe.Pointer(mappingName(id))))
	if handle == 0 {
		return 1
	}
	h := syscall.Handle(handle)
	defer syscall.CloseHandle(h)
	ptr, err := syscall.MapViewOfFile(h, syscall.FILE_MAP_READ, 0, 0, mappingSize)
	if err != nil {
		return 1
	}
	defer syscall.UnmapViewOfFile(ptr)
	src := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), mappingSize)
	length := binary.LittleEndian.Uint32(src)
	if length > mappingSize-4 {
		return 1
	}
	data := bytes.Clone(src[4 : 4+length])
	if fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return 1
	}
	var out bytes.Buffer
	if receiveCommit(path, bytes.NewReader(data), &out) != nil {
		return 1
	}
	if out.String() == "conflict\n" {
		return 3
	}
	if out.String() != "ok\n" {
		return 1
	}
	return 0
}
func adminEntry() {
	if len(os.Args) >= 2 && os.Args[1] == "--admin-save" {
		if len(os.Args) != 4 {
			os.Exit(1)
		}
		os.Exit(elevatedCommit(os.Args[2], os.Args[3]))
	}
}

type shellExecuteInfo struct {
	size, mask                  uint32
	hwnd                        uintptr
	verb, file, params, dir     *uint16
	show                        int32
	instance, items, class, key uintptr
	hotkey                      uint32
	icon, process               syscall.Handle
}

func requestAdminSave(path string, req commitRequest) (snapshot, error) {
	var empty snapshot
	if !fixedPaths(path) {
		return empty, errAdminFailed
	}
	data, e := json.Marshal(req)
	if e != nil || len(data) > mappingSize-4 {
		return empty, errAdminInput
	}
	var nonce [32]byte
	if _, e = rand.Read(nonce[:]); e != nil {
		return empty, errAdminFailed
	}
	id := hex.EncodeToString(nonce[:])
	h, e := createMapping(id, data)
	if e != nil {
		return empty, e
	}
	defer syscall.CloseHandle(h)
	binary := machineBinary()
	info := shellExecuteInfo{mask: 0x40 | 0x100 | 0x400, verb: wideString("runas"), file: wideString(binary),
		dir: wideString(filepath.Dir(binary)), params: wideString(fmt.Sprintf("--admin-save %s %x", id, sha256.Sum256(data)))}
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, why := shell32.NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 || info.process == 0 {
		if why == syscall.Errno(1223) {
			return empty, errAdminDenied
		}
		return empty, errAdminFailed
	}
	defer syscall.CloseHandle(info.process)
	wait, e := syscall.WaitForSingleObject(info.process, 30000)
	var code uint32
	if e != nil || wait != syscall.WAIT_OBJECT_0 || syscall.GetExitCodeProcess(info.process, &code) != nil {
		return empty, errAdminFailed
	}
	if code == 3 {
		return empty, errConflict
	}
	if code != 0 {
		return empty, errAdminFailed
	}
	result, e := readSnapshot(path)
	if e == nil && result.Revision != fmt.Sprintf("%x", sha256.Sum256(req.Document)) {
		return empty, errConflict
	}
	return result, e
}
