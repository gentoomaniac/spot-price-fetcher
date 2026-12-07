pkgname=spot-price-fetcher
pkgver=0.2.0
pkgrel=1
pkgdesc="Loads Nord Pool day-ahead spot prices into PostgreSQL"
arch=('x86_64')
url="https://github.com/gentoomaniac/spot-price-fetcher"
license=('MIT')
options=('!debug')

source=("${pkgname}::${url}/releases/download/v${pkgver}/${pkgname}_${pkgver}_linux-amd64")
sha256sums=('7c6cb7cc83275028a61ddb2648e5ed27b0a1bf1f3786d2ead70eed1d32a61a37')

package() {
  install -Dm755 "${srcdir}/${pkgname}" "${pkgdir}/usr/bin/${pkgname}"
}
