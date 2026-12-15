# Offline context prepared from the approved Linux amd64 observer runtime.
# Supply debugfs and its matching ldd closure in lib/ and lib64/.
FROM rancher/k3s:v1.34.1-k3s1
COPY lib /lib
COPY lib64 /lib64
COPY --chmod=0755 debugfs hostpath-reclaim hostpath-fence hostpath-destruction /bin/
ENV HOME=/tmp K3S_DATA_DIR=/tmp/k3s
