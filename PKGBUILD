pkgname=spot-price-fetcher
pkgver=0.1.1
pkgrel=1
pkgdesc="Loads Nord Pool day-ahead spot prices into PostgreSQL"
arch=('x86_64')
url="https://github.com/gentoomaniac/spot-price-fetcher"
license=('MIT')
options=('!debug')

source=("${pkgname}::${url}/releases/download/v${pkgver}/${pkgname}_${pkgver}_linux-amd64")
sha256sums=('5fa53980d7e7fd91f888c62d065bff7aeaacfcb7625c51dc7bb1b457a13f21f9')

package() {
  install -Dm755 "${srcdir}/${pkgname}" "${pkgdir}/usr/bin/${pkgname}"
}
