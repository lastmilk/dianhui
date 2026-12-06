set -eu
mkdir /tmp/site
cp -R /work/source/. /tmp/site/
mkdir /tmp/site/node_modules
for dependency in /opt/builder/node_modules/*; do
    ln -s "$dependency" /tmp/site/node_modules/
done
node /opt/builder/build.mjs >&2
tar -C /out -cf - .
