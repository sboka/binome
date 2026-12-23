#!/usr/bin/env bash
# L4/L5 target: Alpine + OpenSSH on e2e-net, sshd :2222. Users: pwuser(e2epw), keyuser(pubkey).
set -euo pipefail

docker build -t binome-e2e-target -f - . <<EOF
FROM alpine:3.20
RUN apk add --no-cache openssh && \\
    adduser -D pwuser && echo 'pwuser:e2epw' | chpasswd && \\
    adduser -D keyuser && \\
    ssh-keygen -q -t ed25519 -f /etc/ssh/e2e_hostkey -N '' && \\
    mkdir -p /home/keyuser/.ssh && chmod 700 /home/keyuser/.ssh && \\
    ssh-keygen -q -t ed25519 -f /home/keyuser/.ssh/id_ed25519 -N '' && \\
    mv /home/keyuser/.ssh/id_ed25519.pub /home/keyuser/.ssh/authorized_keys && \\
    chmod 600 /home/keyuser/.ssh/authorized_keys && \\
    chown -R keyuser:keyuser /home/keyuser && \\
    mkdir -p /sftpbox/beta && \\
    echo 'alpha-l4-content' > /sftpbox/alpha.txt && \\
    chown -R pwuser:pwuser /sftpbox && chmod 775 /sftpbox && \\
    for i in 1 2 3; do echo "f\$i" > /sftpbox/beta/f\$i.txt; done && \\
    printf 'ListenAddress 0.0.0.0:2222\\nHostKey /etc/ssh/e2e_hostkey\\nPasswordAuthentication yes\\nPubkeyAuthentication yes\\nSubsystem sftp internal-sftp\\n' > /etc/ssh/sshd_config.e2e
ENTRYPOINT ["/usr/sbin/sshd", "-D", "-f", "/etc/ssh/sshd_config.e2e"]
EOF

docker stop binome-e2e-target 2>/dev/null || true
docker rm -f binome-e2e-target 2>/dev/null || true

docker run -d --name binome-e2e-target --network e2e-net binome-e2e-target

docker cp binome-e2e-target:/home/keyuser/.ssh/id_ed25519 ./keyuser_id_ed25519
echo "target: sshtarget:2222  users: pwuser/e2epw  key: ./keyuser_id_ed25519"
