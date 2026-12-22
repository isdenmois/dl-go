<script setup lang="ts">
import { storeToRefs } from 'pinia'
import { computed, ref, watch } from 'vue'
import { useDownloadsStore } from '../stores/downloads'

const store = useDownloadsStore()
const { config } = storeToRefs(store)

const SEGMENTS = 18
const SEGMENTS_SM = 6

const totalSpeed = computed(() =>
  store.tasks.filter((t) => t.status === 'downloading').reduce((sum, t) => sum + t.speed_mbps, 0),
)

// Scale reference: the configured limit when one is set; otherwise the
// busiest moment of this session, so an unlimited transfer still reads
// against something stable.
const peak = ref(0)
watch(
  totalSpeed,
  (v) => {
    if (v > peak.value) peak.value = v
  },
  { immediate: true },
)

const scale = computed(() => {
  const limit = config.value.speed_limit_mbps
  return limit > 0 ? limit : Math.max(25, peak.value)
})

function litFor(count: number) {
  if (totalSpeed.value <= 0) return 0
  return Math.max(1, Math.min(count, Math.round((totalSpeed.value / scale.value) * count)))
}

const lit = computed(() => litFor(SEGMENTS))
// The segmented meter is this page's signature; it stays (compact) on narrow
// screens instead of degrading to a bare number.
const litSm = computed(() => litFor(SEGMENTS_SM))

const label = computed(() => {
  const limit = config.value.speed_limit_mbps
  const of = limit > 0 ? ` of ${limit} MB/s limit` : ''
  return `${totalSpeed.value.toFixed(1)} megabytes per second${of}`
})
</script>

<template>
  <div class="flex items-center gap-2.5" role="img" :aria-label="label" :title="label">
    <div class="flex items-center gap-[3px] sm:hidden" aria-hidden="true">
      <span
        v-for="i in SEGMENTS_SM"
        :key="i"
        :class="`h-2.5 w-1 rounded-[2px] transition-colors duration-300 ${i <= litSm ? 'bg-accent' : 'bg-border/80'}`"
      ></span>
    </div>
    <div class="hidden items-center gap-[3px] sm:flex" aria-hidden="true">
      <span
        v-for="i in SEGMENTS"
        :key="i"
        :class="`h-2.5 w-1 rounded-[2px] transition-colors duration-300 ${i <= lit ? 'bg-accent' : 'bg-border/80'}`"
      ></span>
    </div>
    <p class="m-0 flex items-baseline gap-1 font-mono text-sm tabular-nums">
      <span :class="totalSpeed > 0 ? 'font-semibold text-text' : 'text-muted'">
        {{ totalSpeed.toFixed(1) }}
      </span>
      <span class="text-[11px] text-muted">MB/s</span>
    </p>
  </div>
</template>
