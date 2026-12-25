/* Reference firmware-owned helper. Build and install with istoreos-files, not Quickstart. */
#define _GNU_SOURCE
#include <ctype.h>
#include <errno.h>
#include <fcntl.h>
#include <linux/loop.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/stat.h>
#include <sys/sysmacros.h>
#include <unistd.h>

static int digits(const char *s) {
    if (!*s) return 0;
    for (; *s; s++) if (!isdigit((unsigned char)*s)) return 0;
    return 1;
}

static int owned_label(const char *s) {
    const char *prefix = "quickstart-guest-";
    if (strncmp(s, prefix, strlen(prefix))) return 0;
    s += strlen(prefix);
    for (int i = 0; i < 32; i++) {
        if (!((s[i] >= '0' && s[i] <= '9') || (s[i] >= 'a' && s[i] <= 'f'))) return 0;
    }
    return s[32] == 0;
}

static int read_line(const char *path, char *out, size_t size) {
    int fd = open(path, O_RDONLY | O_NOFOLLOW | O_CLOEXEC);
    if (fd < 0) return -1;
    ssize_t n = read(fd, out, size);
    int saved = errno;
    close(fd);
    errno = saved;
    if (n <= 0 || (size_t)n == size) return -1;
    out[n] = 0;
    if (out[n - 1] == '\n') out[n - 1] = 0;
    return 0;
}

static int pin_device(const char *name) {
    char path[160], sys[192], raw[64];
    snprintf(path, sizeof(path), "/dev/%s", name);
    int fd = open(path, O_RDONLY | O_NONBLOCK | O_NOFOLLOW);
    if (fd < 0) return -1;
    struct stat st;
    snprintf(sys, sizeof(sys), "/sys/class/block/%s/dev", name);
    unsigned maj, min;
    if (fstat(fd, &st) || !S_ISBLK(st.st_mode) || read_line(sys, raw, sizeof(raw)) ||
        sscanf(raw, "%u:%u", &maj, &min) != 2 || maj != major(st.st_rdev) || min != minor(st.st_rdev)) {
        close(fd);
        return -1;
    }
    return fd;
}

/* 1 = owned, 0 = foreign, -1 = untrusted list. Missing list is an empty projection. */
static int listed_vg(const char *path, const char *vg) {
    int fd = open(path, O_RDONLY | O_NOFOLLOW | O_CLOEXEC);
    if (fd < 0) return errno == ENOENT ? 0 : -1;
    struct stat st;
    if (fstat(fd, &st) || !S_ISREG(st.st_mode) || st.st_uid || (st.st_mode & 0077) || st.st_size > 4096) {
        close(fd);
        return -1;
    }
    char raw[4097];
    ssize_t n = read(fd, raw, sizeof(raw));
    close(fd);
    if (n < 0 || n > 4096) return -1;
    int found = 0;
    for (ssize_t i = 0; i < n;) {
        if (n - i < 33 || raw[i + 32] != '\n') return -1;
        for (int j = 0; j < 32; j++) if (!isalnum((unsigned char)raw[i + j])) return -1;
        if (!strncmp(raw + i, vg, 32)) found = 1;
        i += 33;
    }
    return found;
}

static int dm_owned(const char *name) {
    char path[192], uuid[256];
    snprintf(path, sizeof(path), "/sys/class/block/%s/dm/uuid", name);
    if (read_line(path, uuid, sizeof(uuid))) return -1;
    if (strncmp(uuid, "LVM-", 4)) return 0;
    size_t len = strlen(uuid);
    if (len < 68 || (len > 68 && uuid[68] != '-')) return -1;
    for (int i = 4; i < 68; i++) if (!isalnum((unsigned char)uuid[i])) return -1;
    char vg[33];
    memcpy(vg, uuid + 4, 32);
    vg[32] = 0;
    int a = listed_vg("/etc/quickstart/storage/hotplug-owned-vgs.system.list", vg);
    int b = listed_vg("/etc/quickstart/storage/hotplug-owned-vgs.hostapp.list", vg);
    if (a < 0 || b < 0) return -1;
    return a || b;
}

static int loop_owned(int fd) {
    struct loop_info64 info;
    memset(&info, 0, sizeof(info));
    if (ioctl(fd, LOOP_GET_STATUS64, &info)) return -1;
    char name[LO_NAME_SIZE + 1];
    memcpy(name, info.lo_file_name, LO_NAME_SIZE);
    name[LO_NAME_SIZE] = 0;
    if (!owned_label(name)) return 0;
    return (info.lo_flags & (LO_FLAGS_READ_ONLY | LO_FLAGS_AUTOCLEAR)) ==
        (LO_FLAGS_READ_ONLY | LO_FLAGS_AUTOCLEAR) ? 1 : -1;
}

int main(int argc, char **argv) {
    if (argc == 2 && !strcmp(argv[1], "--version")) {
        puts("system-block-hotplug-policy-v3");
        return 0;
    }
    if (argc != 2 || (strcmp(argv[1], "block") && strcmp(argv[1], "port"))) return 2;
    const char *action = getenv("ACTION"), *name = getenv("DEVNAME");
    if (!action || !name || strlen(name) > 127) return 2;
    if (!strcmp(action, "remove")) return 0; /* owner unmounts before destroying dm/loop */
    if (strcmp(action, "add")) return 0;
    int dm = !strncmp(name, "dm-", 3), loop = !strncmp(name, "loop", 4);
    if ((!dm && !loop) || !digits(name + (dm ? 3 : 4))) return 2;
    int fd = pin_device(name);
    if (fd < 0) return 1; /* failed identity never authorizes a mount */
    int owned = dm ? dm_owned(name) : loop_owned(fd);
    if (owned != 0) { close(fd); return owned < 0 ? 1 : 0; }
    /* Keep the exact block device open through the system command. */
    if (dm && dm_owned(name) != 0) { close(fd); return 1; }
    if (!strcmp(argv[1], "port")) {
        char *const args[] = {"/usr/libexec/blockmount.sh", NULL};
        execv(args[0], args);
    } else {
        char *const args[] = {"/sbin/block", "hotplug", NULL};
        execv(args[0], args);
    }
    close(fd);
    return 1;
}
