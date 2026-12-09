set -eu
mkdir /tmp/site
cp -R /work/source/. /tmp/site/
mkdir /tmp/site/node_modules
for dependency in /opt/builder/node_modules/*; do
    ln -s "$dependency" /tmp/site/node_modules/
done
if [ "${DIANHUI_BUILD_KIND:-}" = knowledge ]; then
    xlog -source=/tmp/site -build=/out -readonly -sitename="${DIANHUI_SITE_TITLE:-点汇知识库}" >&2
    node /opt/builder/postprocess-xlog.mjs /out "${DIANHUI_SITE_SLUG:?missing site slug}"
else
    node /opt/builder/build.mjs >&2
fi
tar -C /out -cf - .
