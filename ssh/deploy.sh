#!/bin/sh
# Build the image here and (re)start it on a machine with Docker and compose:
#   ssh/deploy.sh pi@192.168.x.x
#   ssh/deploy.sh ssh://root@example.com:2222 22
# The second one puts the game on port 22, on a machine where the admin login
# has moved to 2222. The port is remembered; without one it's 2222.
# Everything lives in /opt/woordje-ssh there.
set -eu
host=${1:?usage: ssh/deploy.sh user@host [port]}
port=${2:-}
cd "$(dirname "$0")/.."

remote() {
  ssh -o PubkeyAuthentication=yes -o PreferredAuthentications=publickey "$host" "$@"
}

machine=$(remote uname -m)
case $machine in
  x86_64) arch=amd64 ;;
  aarch64) arch=arm64 ;;
  *) echo "don't know how to build for '$machine'" >&2; exit 1 ;;
esac

# Never take a port from something else, least of all from the admin login
if [ -n "$port" ]; then
  remote "docker port woordje-ssh 2222/tcp 2>/dev/null | grep -q ':$port\$' || [ -z \"\$(ss -Hltn 'sport = :$port')\" ]" || {
    echo "port $port is in use on $host" >&2
    exit 1
  }
fi

docker build --platform "linux/$arch" -f ssh/Dockerfile -t "woordje-ssh:$arch" .
docker save "woordje-ssh:$arch" | gzip | remote "gunzip | docker load && docker tag woordje-ssh:$arch woordje-ssh:local"
remote '[ -w /opt/woordje-ssh ] || sudo install -d -o "$(id -u)" -g "$(id -g)" /opt/woordje-ssh'
COPYFILE_DISABLE=1 tar -C ssh -cf - compose.yml seccomp.json | remote 'tar -C /opt/woordje-ssh --no-same-owner -xf -'
[ -z "$port" ] || remote "echo WOORDJE_PORT=$port > /opt/woordje-ssh/.env"
remote 'cd /opt/woordje-ssh &&
  sudo install -d -m 700 data && sudo chown -R 52222:52222 data &&
  docker compose up -d && docker compose ps'
