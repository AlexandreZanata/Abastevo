package com.anpfuel.data.local.preferences
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test
class TrainingTermsSourceTest {
 @Test fun `full canonical bytes are available offline and hash identically`() {
  val bytes=javaClass.classLoader!!.getResourceAsStream(TrainingTermsSource.FILE)!!.readBytes()
  val terms=TrainingTermsSource.decode(bytes)
  assertEquals("training-terms-v2",terms.version)
  assertEquals(EXPECTED,terms.digest)
  assertTrue(terms.text.contains("67.852.667/0001-93"));assertTrue(terms.text.contains("Esta autorização começa desativada."))
  assertTrue(terms.text.endsWith("\n"));assertTrue(terms.text.contains("7. Direitos e alterações"))
 }
 @Test fun `invalid and oversized document cannot grant authority`() {
  for(bytes in listOf(byteArrayOf(-1),ByteArray(65537),byteArrayOf())) assertThrows(IllegalArgumentException::class.java) { TrainingTermsSource.decode(bytes) }
 }
 companion object { const val EXPECTED="4ecc34fb9228f6c186c15e7f0e97d43b4042c4b223912071db1198af4fa5996d" }
}
