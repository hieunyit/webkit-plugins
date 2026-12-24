# LAB: ptrace-class syscalls on the caller itself (allowed by the kernel and by Yama); EPERM here means seccomp.
import ctypes, errno, os
libc = ctypes.CDLL(None, use_errno=True)
def res(ok):
    return "ok" if ok else errno.errorcode.get(ctypes.get_errno(), str(ctypes.get_errno()))
pid = os.fork()
if pid == 0:
    r = libc.ptrace(0, 0, 0, 0)  # PTRACE_TRACEME
    os._exit(0 if r == 0 else ctypes.get_errno())
_, st = os.waitpid(pid, 0)
code = os.WEXITSTATUS(st)
out = ["ptrace=" + ("ok" if code == 0 else errno.errorcode.get(code, str(code)))]
class iovec(ctypes.Structure):
    _fields_ = [("base", ctypes.c_void_p), ("len", ctypes.c_size_t)]
src = ctypes.create_string_buffer(b"x" * 8); dst = ctypes.create_string_buffer(8)
l = iovec(ctypes.cast(dst, ctypes.c_void_p), 8); r = iovec(ctypes.cast(src, ctypes.c_void_p), 8)
out.append("process_vm_readv=" + res(libc.syscall(310, os.getpid(), ctypes.byref(l), 1, ctypes.byref(r), 1, 0) == 8))
out.append("process_vm_writev=" + res(libc.syscall(311, os.getpid(), ctypes.byref(l), 1, ctypes.byref(r), 1, 0) == 8))
pfd = libc.syscall(434, os.getpid(), 0)  # pidfd_open
out.append("pidfd_getfd=" + (res(libc.syscall(438, pfd, 0, 0) >= 0) if pfd >= 0 else "no-pidfd_open"))
print(" ".join(out))
