pkgname=spot-price-fetcher
pkgver=0.1.0
pkgrel=1
pkgdesc="Loads Nord Pool day-ahead spot prices into PostgreSQL"
arch=('x86_64')
url="https://github.com/gentoomaniac/spot-price-fetcher"
license=('MIT')
options=('!debug')

source=("${pkgname}::${url}/releases/download/v${pkgver}/${pkgname}_${pkgver}_linux-amd64")
sha256sums=('SKIP') # replaced with the release binary sha256 after the first release

package() {
  install -Dm755 "${srcdir}/${pkgname}" "${pkgdir}/usr/bin/${pkgname}"
}
