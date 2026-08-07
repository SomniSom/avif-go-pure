// Reference harness: runs libaom's av1_inv_txfm2d_add_*_c over deterministic
// pseudo-random coefficients and prints an FNV-1a-64 hash of the resulting
// pixel block, so the Go implementation can be checked against it bit-exactly.
#include <stdio.h>
#include <stdint.h>
#include <string.h>
#include <stdlib.h>

typedef void (*inv_fn)(const int32_t *input, uint16_t *output, int stride,
                       int tx_type, int bd);

#define DECL(W, H) void av1_inv_txfm2d_add_##W##x##H##_c(const int32_t *, uint16_t *, int, int, int);
DECL(4,4) DECL(8,8) DECL(16,16) DECL(32,32) DECL(64,64)
DECL(4,8) DECL(8,4) DECL(8,16) DECL(16,8) DECL(16,32) DECL(32,16)
DECL(32,64) DECL(64,32) DECL(4,16) DECL(16,4) DECL(8,32) DECL(32,8)
DECL(16,64) DECL(64,16)

static inv_fn pick(int w, int h) {
#define P(W, H) if (w == W && h == H) return av1_inv_txfm2d_add_##W##x##H##_c;
  P(4,4) P(8,8) P(16,16) P(32,32) P(64,64)
  P(4,8) P(8,4) P(8,16) P(16,8) P(16,32) P(32,16)
  P(32,64) P(64,32) P(4,16) P(16,4) P(8,32) P(32,8)
  P(16,64) P(64,16)
  return NULL;
}

static uint64_t rng_state;
static uint64_t rng_next(void) {
  uint64_t x = rng_state;
  x ^= x >> 12;
  x ^= x << 25;
  x ^= x >> 27;
  rng_state = x;
  return x * 0x2545F4914F6CDD1DULL;
}

int main(int argc, char **argv) {
  int dump = argc > 1 && strcmp(argv[1], "-dump") == 0;
  int w, h, txtype, bd;
  unsigned long long seed;
  long range;
  static int32_t input[32 * 32];
  static uint16_t out[64 * 64];
  while (scanf("%d %d %d %d %llu %ld", &w, &h, &txtype, &bd, &seed, &range) == 6) {
    inv_fn fn = pick(w, h);
    if (!fn) { printf("NOFN\n"); continue; }
    int tw = w < 32 ? w : 32;
    int th = h < 32 ? h : 32;
    rng_state = seed;
    // libaom's inverse transforms read their coefficients transposed relative
    // to the specification's Dequant array, so the raster order coefficient
    // stream is written column by column here.
    for (int i = 0; i < th; i++)
      for (int j = 0; j < tw; j++)
        input[j * th + i] = (int32_t)((rng_next() >> 33) % (uint64_t)(2 * range + 1)) - range;
    uint16_t base = (uint16_t)(1 << (bd - 1));
    for (int i = 0; i < w * h; i++) out[i] = base;
    fn(input, out, w, txtype, bd);
    uint64_t hash = 1469598103934665603ULL;
    for (int i = 0; i < h; i++) {
      for (int j = 0; j < w; j++) {
        uint16_t v = out[i * w + j];
        hash = (hash ^ (v & 0xFF)) * 1099511628211ULL;
        hash = (hash ^ (v >> 8)) * 1099511628211ULL;
      }
    }
    printf("%016llx\n", (unsigned long long)hash);
    if (dump) {
      for (int i = 0; i < h; i++) {
        for (int j = 0; j < w; j++) printf("%d ", (int)out[i * w + j]);
        printf("\n");
      }
    }
    fflush(stdout);
  }
  return 0;
}
