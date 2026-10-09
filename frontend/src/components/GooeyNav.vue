<script setup lang="ts">
import { ref, watch, onMounted, onBeforeUnmount, nextTick } from 'vue'
import './GooeyNav.css'

export interface GooeyNavItem {
  label: string
  value: string
}

const props = withDefaults(
  defineProps<{
    items: GooeyNavItem[]
    modelValue: string
    animationTime?: number
    particleCount?: number
    particleDistances?: [number, number]
    particleR?: number
    timeVariance?: number
    colors?: number[]
  }>(),
  {
    animationTime: 600,
    particleCount: 15,
    particleDistances: () => [90, 10] as [number, number],
    particleR: 100,
    timeVariance: 300,
    colors: () => [1, 2, 3, 1, 2, 3, 1, 4]
  }
)

const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

const containerRef = ref<HTMLDivElement | null>(null)
const navRef = ref<HTMLUListElement | null>(null)
const filterRef = ref<HTMLSpanElement | null>(null)
const textRef = ref<HTMLSpanElement | null>(null)
const activeIndex = ref(Math.max(0, props.items.findIndex((i) => i.value === props.modelValue)))

watch(
  () => props.modelValue,
  (v) => {
    const idx = props.items.findIndex((i) => i.value === v)
    if (idx >= 0 && idx !== activeIndex.value) select(idx, true)
  }
)

const noise = (n = 1) => n / 2 - Math.random() * n

function getXY(distance: number, pointIndex: number, totalPoints: number): [number, number] {
  const angle = ((360 + noise(8)) / totalPoints) * pointIndex * (Math.PI / 180)
  return [distance * Math.cos(angle), distance * Math.sin(angle)]
}

function makeParticles(element: HTMLElement) {
  const d = props.particleDistances
  const r = props.particleR
  const bubbleTime = props.animationTime * 2 + props.timeVariance
  element.style.setProperty('--time', `${bubbleTime}ms`)
  for (let i = 0; i < props.particleCount; i++) {
    const t = props.animationTime * 2 + noise(props.timeVariance * 2)
    const total = props.particleCount
    const start = getXY(d[0], total - i, total)
    const end = getXY(d[1] + noise(7), total - i, total)
    const scale = 1 + noise(0.2)
    const color = props.colors[Math.floor(Math.random() * props.colors.length)]
    let rotate = noise(r / 10)
    rotate = rotate > 0 ? (rotate + r / 20) * 10 : (rotate - r / 20) * 10
    element.classList.remove('active')
    setTimeout(() => {
      const particle = document.createElement('span')
      const point = document.createElement('span')
      particle.classList.add('particle')
      particle.style.setProperty('--start-x', `${start[0]}px`)
      particle.style.setProperty('--start-y', `${start[1]}px`)
      particle.style.setProperty('--end-x', `${end[0]}px`)
      particle.style.setProperty('--end-y', `${end[1]}px`)
      particle.style.setProperty('--time', `${t}ms`)
      particle.style.setProperty('--scale', `${scale}`)
      particle.style.setProperty('--color', `var(--gooey-pill)`)
      particle.style.setProperty('--rotate', `${rotate}deg`)
      void color
      point.classList.add('point')
      particle.appendChild(point)
      element.appendChild(particle)
      requestAnimationFrame(() => element.classList.add('active'))
      setTimeout(() => {
        try {
          element.removeChild(particle)
        } catch {
          /* noop */
        }
      }, t)
    }, 30)
  }
}

function updateEffectPosition(element: HTMLElement) {
  if (!containerRef.value || !filterRef.value || !textRef.value) return
  const containerRect = containerRef.value.getBoundingClientRect()
  const pos = element.getBoundingClientRect()
  const styles = {
    left: `${pos.x - containerRect.x}px`,
    top: `${pos.y - containerRect.y}px`,
    width: `${pos.width}px`,
    height: `${pos.height}px`
  }
  Object.assign(filterRef.value.style, styles)
  Object.assign(textRef.value.style, styles)
  textRef.value.innerText = element.innerText
}

function select(index: number, silent = false) {
  if (!navRef.value) return
  const li = navRef.value.querySelectorAll('li')[index] as HTMLElement | undefined
  if (!li) return
  activeIndex.value = index
  updateEffectPosition(li)
  if (filterRef.value) {
    filterRef.value.querySelectorAll('.particle').forEach((p) => {
      try {
        filterRef.value!.removeChild(p)
      } catch {
        /* noop */
      }
    })
  }
  if (textRef.value) {
    textRef.value.classList.remove('active')
    void textRef.value.offsetWidth
    textRef.value.classList.add('active')
  }
  if (filterRef.value && !silent) makeParticles(filterRef.value)
  if (!silent) emit('update:modelValue', props.items[index].value)
}

let observer: ResizeObserver | null = null

onMounted(async () => {
  await nextTick()
  select(activeIndex.value < 0 ? 0 : activeIndex.value, true)
  textRef.value?.classList.add('active')
  if (containerRef.value) {
    observer = new ResizeObserver(() => {
      const li = navRef.value?.querySelectorAll('li')[activeIndex.value] as HTMLElement | undefined
      if (li) updateEffectPosition(li)
    })
    observer.observe(containerRef.value)
  }
  window.addEventListener('resize', onResize)
})

function onResize() {
  const li = navRef.value?.querySelectorAll('li')[activeIndex.value] as HTMLElement | undefined
  if (li) updateEffectPosition(li)
}

onBeforeUnmount(() => {
  observer?.disconnect()
  window.removeEventListener('resize', onResize)
})
</script>

<template>
  <div class="gooey-nav-container" ref="containerRef">
    <nav :aria-label="'视图切换'">
      <ul ref="navRef">
        <li v-for="(item, index) in items" :key="item.value" :class="{ active: activeIndex === index }">
          <button type="button" @click="select(index)">{{ item.label }}</button>
        </li>
      </ul>
    </nav>
    <span class="effect filter" ref="filterRef" aria-hidden="true" />
    <span class="effect text" ref="textRef" aria-hidden="true" />
  </div>
</template>
