pkgname=spot-price-fetcher
pkgver=0.3.0
pkgrel=1
pkgdesc="Loads Nord Pool day-ahead spot prices into PostgreSQL"
arch=('x86_64')
url="https://github.com/gentoomaniac/spot-price-fetcher"
license=('MIT')
options=('!debug')

source=("${pkgname}::${url}/releases/download/v${pkgver}/${pkgname}_${pkgver}_linux-amd64")
sha256sums=('3f86b95ad1c1934337a1de580e194090fd74a7d3fc9359497ec8d0e0a47a38de')

package() {
  install -Dm755 "${srcdir}/${pkgname}" "${pkgdir}/usr/bin/${pkgname}"
}
