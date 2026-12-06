set -eu
export HOME=/tmp
node /opt/dianhui/render.mjs /work/source /out >&2
tar -C /out -cf - .
