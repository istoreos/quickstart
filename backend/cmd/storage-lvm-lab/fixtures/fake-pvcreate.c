/* Test-only process: mimic LVM closing inherited descriptors, never touch PVs. */
#define _GNU_SOURCE
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

int main(int argc, char **argv) {
    const char *base = "/etc/quickstart/storage/m05-3d0a-supervisor";
    const char *ready = getenv("QUICKSTART_LAB_READY");
    const char *release = getenv("QUICKSTART_LAB_RELEASE");
    if (getuid() || argc < 2 || !ready || !release ||
        strncmp(ready, base, strlen(base)) || strncmp(release, base, strlen(base)))
        return 91;
    for (int fd = 3; fd < 4096; fd++) close(fd);
    int fd = open(ready, O_WRONLY | O_CREAT | O_EXCL, 0600);
    if (fd < 0) return 92;
    dprintf(fd, "%d\n%d\n%s\n", getpid(), getppid(), argv[argc - 1]);
    if (fsync(fd)) return 93;
    close(fd);
    const struct timespec interval = {.tv_sec = 0, .tv_nsec = 100000000};
    while (access(release, F_OK)) nanosleep(&interval, NULL);
    return 0;
}
