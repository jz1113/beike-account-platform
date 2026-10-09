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
  }>(),
  {
    animationTime: 600
  }
)

const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

const containerRef = ref<HTMLDivElement | null>(null)
const navRef = ref<HTMLUListElement | null>(null)
const filterRef = ref<HTMLSpanElement | null>(null)
const textRef = ref<HTMLSpanElement | null>(null)
const activeIndex = ref(
  Math.max(
    0,
    props.items.findIndex((i) => i.value === props.modelValue)
  )
)

watch(
  () => props.modelValue,
  (v) => {
    const idx = props.items.findIndex((i) => i.value === v)
    if (idx >= 0 && idx !== activeIndex.value) select(idx, true)
  }
)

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
  if (textRef.value) {
    textRef.value.classList.remove('active')
    void textRef.value.offsetWidth
    textRef.value.classList.add('active')
  }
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
})

onBeforeUnmount(() => {
  observer?.disconnect()
})
</script>

<template>
  <div class="gooey-nav-container" ref="containerRef">
    <nav :aria-label="'视图切换'">
      <ul ref="navRef">
        <li
          v-for="(item, index) in items"
          :key="item.value"
          :class="{ active: activeIndex === index }"
        >
          <button type="button" @click="select(index)">{{ item.label }}</button>
        </li>
      </ul>
    </nav>
    <span class="effect filter" ref="filterRef" aria-hidden="true" />
    <span class="effect text" ref="textRef" aria-hidden="true" />
  </div>
</template>
