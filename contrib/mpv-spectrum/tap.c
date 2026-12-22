// Linux LADSPA tap for the disposable branch of mpv's audio filter graph.
#include <ladspa.h>
#include <stdatomic.h>
#include <stdint.h>
#include <stdlib.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <unistd.h>

#define CAPACITY 262144
typedef struct {
  _Atomic uint64_t head;
  float samples[CAPACITY][3];
} Ring;

typedef struct {
  float *ports[5];
  Ring *ring;
} Tap;

static LADSPA_Handle create(const LADSPA_Descriptor *desc, unsigned long rate) {
  (void)desc;
  (void)rate;
  Tap *tap = calloc(1, sizeof *tap);
  struct stat st;
  // FD 3 is inherited only by the child launched by musicfox.
  if (tap && !fstat(3, &st) && st.st_size == sizeof(Ring)) {
    void *mem = mmap(NULL, sizeof(Ring), PROT_READ | PROT_WRITE,
                     MAP_SHARED | MAP_POPULATE, 3, 0);
    if (mem != MAP_FAILED)
      tap->ring = mem;
  }
  return tap;
}

static void connect_port(LADSPA_Handle h, unsigned long port, float *buf) {
  ((Tap *)h)->ports[port] = buf;
}

static void run(LADSPA_Handle h, unsigned long count) {
  Tap *tap = h;
  Ring *ring = tap->ring;
  float **p = tap->ports;
  uint64_t head = ring ? atomic_load(&ring->head) : 0;
  for (unsigned long i = 0; i < count; i++) {
    if (ring) {
      float *sample = ring->samples[(head + i) % CAPACITY];
      sample[0] = p[0][i];
      sample[1] = p[1][i];
      sample[2] = p[2][i];
    }
    p[3][i] = p[0][i];
    p[4][i] = p[1][i];
  }
  if (ring)
    atomic_store(&ring->head, head + count);
}

static void destroy(LADSPA_Handle h) {
  Tap *tap = h;
  if (tap->ring)
    munmap(tap->ring, sizeof(Ring));
  free(tap);
}

const LADSPA_Descriptor *ladspa_descriptor(unsigned long index) {
  static const LADSPA_PortDescriptor ports[] = {
      LADSPA_PORT_AUDIO | LADSPA_PORT_INPUT,
      LADSPA_PORT_AUDIO | LADSPA_PORT_INPUT,
      LADSPA_PORT_AUDIO | LADSPA_PORT_INPUT,
      LADSPA_PORT_AUDIO | LADSPA_PORT_OUTPUT,
      LADSPA_PORT_AUDIO | LADSPA_PORT_OUTPUT};
  static const char *const names[] = {"Left", "Right", "PTS", "Out L", "Out R"};
  static const LADSPA_PortRangeHint hints[5] = {0};
  static const LADSPA_Descriptor descriptor = {.UniqueID = 43219,
                                               .Label = "foxtap",
                                               .Name = "Musicfox PCM tap",
                                               .Maker = "Musicfox",
                                               .Copyright =
                                                   "See repository license",
                                               .PortCount = 5,
                                               .PortDescriptors = ports,
                                               .PortNames = names,
                                               .PortRangeHints = hints,
                                               .instantiate = create,
                                               .connect_port = connect_port,
                                               .run = run,
                                               .cleanup = destroy};
  return index ? NULL : &descriptor;
}
