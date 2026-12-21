package catalog

// Benefit is a "why shop here" card.
type Benefit struct {
	Title string
	Text  string
}

// Step is a how-to-order step.
type Step struct {
	Title string
	Text  string
}

// FAQ is an accordion entry.
type FAQ struct {
	Q string
	A string
}

// DefaultBenefits, DefaultSteps and DefaultFAQs are the storefront editorial copy
// (overridable later through settings if needed).
var DefaultBenefits = []Benefit{
	{
		Title: "Stok Selalu Diperbarui",
		Text:  "Status Ready Stock, Pre-Order, dan Habis diperbarui langsung oleh tim toko, jadi Anda tidak perlu menebak ketersediaan.",
	},
	{
		Title: "Pesan Tanpa Ribet",
		Text:  "Tidak perlu daftar akun atau memasukkan data pembayaran di sini. Klik Pesan via WhatsApp, pilih varian, lalu kirim — kami balas di jam operasional.",
	},
	{
		Title: "Checkout Aman di Marketplace",
		Text:  "Ingin gratis ongkir atau COD? Klik Beli di Shopee untuk menyelesaikan pesanan dengan perlindungan pembayaran marketplace.",
	},
}

// DefaultSteps describes the 3-step ordering flow.
var DefaultSteps = []Step{
	{
		Title: "Pilih Produk & Varian",
		Text:  "Cari produk lewat kategori atau kolom pencarian, lalu buka halaman detail untuk melihat harga, stok, dan pilihan varian.",
	},
	{
		Title: "Klik Pesan via WhatsApp atau Beli di Shopee",
		Text:  "Pesan via WhatsApp akan membuka chat dengan format lengkap (nama produk, varian, SKU, harga, dan tautan halaman). Tombol Shopee membuka produk di toko marketplace kami.",
	},
	{
		Title: "Selesaikan Pembayaran",
		Text:  "Tim kami mengonfirmasi ketersediaan dan total pembayaran via WhatsApp, atau selesaikan langsung pesanan Anda di Shopee.",
	},
}

// DefaultFAQs are the frequently asked questions on the home page.
var DefaultFAQs = []FAQ{
	{
		Q: "Apakah bisa bayar di tempat (COD)?",
		A: "Bisa. COD dan gratis ongkir mengikuti promo yang sedang berlaku di toko Shopee kami. Untuk pesanan via WhatsApp, metode pembayaran dan pengiriman dikonfirmasi terlebih dahulu oleh tim kami.",
	},
	{
		Q: "Apakah harga di katalog sama dengan di Shopee?",
		A: "Harga di katalog diperbarui secara berkala dan dapat berbeda dengan promo marketplace. Harga final yang berlaku adalah harga yang dikonfirmasi saat pemesanan.",
	},
	{
		Q: "Berapa lama pesanan Pre-Order diproses?",
		A: "Estimasi proses pre-order adalah 7–14 hari kerja setelah pembayaran dikonfirmasi. Tim kami akan mengabari perkembangan pesanan Anda melalui WhatsApp.",
	},
	{
		Q: "Bagaimana cara memesan lewat WhatsApp?",
		A: "Buka halaman produk, pilih varian, lalu klik Pesan via WhatsApp. Pesan akan terisi otomatis dengan nama produk, varian, SKU, harga, dan tautan produk. Anda tinggal menekan tombol kirim.",
	},
}
