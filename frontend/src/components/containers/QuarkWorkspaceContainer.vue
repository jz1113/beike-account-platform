<script setup lang="ts">
import { defineAsyncComponent, ref } from 'vue'
import QuarkUploadReceipt from '../QuarkUploadReceipt.vue'
import type { NavPreset } from '../../types/navigation'
import type { QuarkFilters, QuarkUploadReceipt as QuarkReceiptModel } from '../../types/quark'

const QuarkAuthView = defineAsyncComponent(() => import('../../views/QuarkAuthView.vue'))

defineProps<{
  page: string
  quarkForm?: 'batch' | 'customer'
  me: any
  orgs: any[]
  global: boolean
  canRegister: boolean
  quarkPreset: { orgId: number; filters: QuarkFilters; token: number } | null
}>()

const quarkReceipt = defineModel<QuarkReceiptModel | null>('receipt', { default: null })

const emit = defineEmits<{
  navigate: [page: string]
  navigatePreset: [page: string, preset: NavPreset]
  completed: []
  receipt: [result: QuarkReceiptModel]
  loaded: []
}>()

const childView = ref<{ refresh?: (silent?: boolean) => Promise<void> } | null>(null)
defineExpose({ refresh: (silent?: boolean) => childView.value?.refresh?.(silent) })
</script>

<template>
  <QuarkUploadReceipt
    v-model="quarkReceipt"
    :global="global"
    @navigate="emit('navigate', $event)"
    @completed="emit('completed')"
  />

  <QuarkAuthView
    v-if="page === 'quark' || quarkForm"
    :key="page + me.id"
    ref="childView"
    :form="quarkForm"
    :user="me"
    :organizations="orgs"
    :global="global"
    :can-register="canRegister"
    :preset-org-id="quarkPreset?.orgId"
    :preset-filters="quarkPreset?.filters"
    :preset-token="quarkPreset?.token || 0"
    @receipt="emit('receipt', $event)"
    @navigate="(target, preset) => emit('navigatePreset', target, preset)"
    @loaded="emit('loaded')"
  />
</template>
