pkgname=clankbox
pkgver=0.2.0
pkgrel=1
pkgdesc='Project sandboxes for coding agents'
arch=('x86_64')
license=('MIT')
depends=('podman' 'shadow' 'passt')
optdepends=("openssh: desktop SSH connections")
makedepends=('go' 'make')
source=(harness.go shutdown.go menu.go completion.go ssh.go session.go main.go registry.go config.go engine.go network.go wizard.go tea.go terminal.go progress.go go.mod go.sum Makefile LICENSE)
sha256sums=()
for f in "${source[@]}"; do sha256sums+=('SKIP'); done
build() { make all; }
check() { go vet -tags tea ./...; }
package() {
  make install DESTDIR="$pkgdir" PREFIX=/usr
  install -Dm644 LICENSE "$pkgdir/usr/share/licenses/$pkgname/LICENSE"
}
