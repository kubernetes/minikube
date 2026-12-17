### Increase inotify limits

Increasing the host inotify limits may be required for workloads
that use many filesystem watches or instances:

```shell
sudo tee /etc/sysctl.d/99-minikube-inotify.conf <<EOF
fs.inotify.max_user_watches = 524288
fs.inotify.max_user_instances = 512
EOF

sudo sysctl --system