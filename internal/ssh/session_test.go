package ssh

import (
	"testing"
)

func TestParseCwdFromStream(t *testing.T) {
	tests := []struct {
		name     string
		input    []byte
		expected string
	}{
		{
			name:     "OSC 7 escape sequence",
			input:    []byte("\x1b]7;file://beelink/home/user\x1b\\"),
			expected: "/home/user",
		},
		{
			name:     "Ubuntu/Debian root prompt in /home",
			input:    []byte("\x1b[01;32mroot@beelink\x1b[00m:\x1b[01;34m/home\x1b[00m# "),
			expected: "/home",
		},
		{
			name:     "Root prompt in /var/log",
			input:    []byte("root@beelink:/var/log# "),
			expected: "/var/log",
		},
		{
			name:     "Root prompt in home ~",
			input:    []byte("root@beelink:~# "),
			expected: "/root",
		},
		{
			name:     "Root prompt in subfolder ~/.ssh",
			input:    []byte("root@beelink:~/.ssh# "),
			expected: "/root/.ssh",
		},
		{
			name:     "CentOS style prompt",
			input:    []byte("[root@beelink /etc]# "),
			expected: "/etc",
		},
		{
			name:     "Standard user prompt in /home/gamer",
			input:    []byte("gamer@beelink:/home/gamer$ "),
			expected: "/home/gamer",
		},
		{
			name:     "Debian/Ubuntu OSC 0 window title on sudo -s",
			input:    []byte("\x1b]0;root@beelink: /home\x07"),
			expected: "/home",
		},
		{
			name:     "Ubuntu prompt with trailing ANSI color reset code",
			input:    []byte("\x1b]0;root@beelink: /home\x07\x1b[01;32mroot@beelink\x1b[00m:\x1b[01;34m/home\x1b[00m# \x1b[00m"),
			expected: "/home",
		},
		{
			name:     "Raspbian window title on sudo -s in /boot/firmware",
			input:    []byte("\x1b]0;root@rasptainer: /boot/firmware\x07"),
			expected: "/boot/firmware",
		},
		{
			name:     "Multiple OSC 0 sequences picks latest match",
			input:    []byte("\x1b]0;user@rasptainer: /home/user\x07\x1b]0;root@rasptainer: /boot/firmware\x07"),
			expected: "/boot/firmware",
		},
		{
			name:     "Debian chroot in window title",
			input:    []byte("\x1b]0;(rasptainer)root@rasptainer: /etc/systemd/user\x07"),
			expected: "/etc/systemd/user",
		},
		{
			name:     "Direct title path without hostname",
			input:    []byte("\x1b]0;/boot/firmware\x07"),
			expected: "/boot/firmware",
		},
		{
			name:     "Root prompt in /",
			input:    []byte("root@rasptainer:/# "),
			expected: "/",
		},
		{
			name:     "User returning from sudo to normal user with subfolder",
			input:    []byte("user@rasptainer:~/manual_backups$ "),
			expected: "/home/user/manual_backups",
		},
		{
			name:     "Debian Bookworm root prompt with bracketed paste mode",
			input:    []byte("root@rasptainer:/etc/systemd/user# \x1b[?2004h"),
			expected: "/etc/systemd/user",
		},
		{
			name:     "Debian Bookworm root prompt in home with bracketed paste mode",
			input:    []byte("root@rasptainer:~# \x1b[?2004h"),
			expected: "/root",
		},
		{
			name:     "Debian Bookworm root prompt in /home/user with bracketed paste mode",
			input:    []byte("root@rasptainer:/home/user# \x1b[?2004h"),
			expected: "/home/user",
		},
		{
			name:     "Random command output without prompt ending",
			input:    []byte("total 12\ndrwxr-xr-x 2 root root 4096 Oct 15 12:00 home\n"),
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseCwdFromStream(tt.input)
			if got != tt.expected {
				t.Errorf("parseCwdFromStream() = %q, expected %q", got, tt.expected)
			}
		})
	}
}

func TestWrapCommandWithCWD(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		cwd  string
		want string
	}{
		{
			name: "empty cwd leaves command untouched",
			cmd:  "uname -a",
			cwd:  "",
			want: "uname -a",
		},
		{
			name: "posix absolute path preserved verbatim",
			cmd:  "uname -a",
			cwd:  "/var/log",
			want: "cd -- '/var/log' && (uname -a)",
		},
		{
			name: "posix path with single quote escaped",
			cmd:  "ls",
			cwd:  "/tmp/it's here",
			want: `cd -- '/tmp/it'\''s here' && (ls)`,
		},
		{
			name: "posix relative path preserved",
			cmd:  "make test",
			cwd:  "./build",
			want: "cd -- './build' && (make test)",
		},
		{
			name: "windows backslash drive path uses cd /d",
			cmd:  "dir",
			cwd:  `C:\Users\Madgosht\Downloads`,
			want: `cd /d "C:\Users\Madgosht\Downloads" && (dir)`,
		},
		{
			name: "windows forward-slash drive path converts slashes for cd /d",
			cmd:  "dir",
			cwd:  "D:/work/my app",
			want: `cd /d "D:\work\my app" && (dir)`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := wrapCommandWithCWD(tc.cmd, tc.cwd); got != tc.want {
				t.Errorf("wrapCommandWithCWD(%q, %q) = %q, want %q", tc.cmd, tc.cwd, got, tc.want)
			}
		})
	}
}
