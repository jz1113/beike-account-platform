<script setup lang="ts">
import { defineAsyncComponent, ref } from 'vue'
import QuarkUploadReceipt from '../QuarkUploadReceipt.vue'
import type { NavPreset } from '../../types/navigation'
import type { QuarkFilters, QuarkUploadReceipt as QuarkReceiptModel } from '../../types/quark'

const QuarkAuthView = defineAsyncComponent(() => import('../../views/QuarkAuthView.vue'))
const QuarkBatchesView = defineAsyncComponent(() => import('../../views/QuarkBatchesView.vue'))

defineProps<{
  page: string
  quarkForm?: 'batch' | 'single' | 'customer'
  me: any
  orgs: any[]
  global: boolean
  canRegister: boolean
  quarkConfirmCount: number | null
  quarkConfirmationId: number
  quarkPreset: { orgId: number; filters: QuarkFilters; token: number } | null
}>()

const quarkReceipt = defineModel<QuarkReceiptModel | null>('receipt', { default: null })

const emit = defineEmits<{
  navigate: [page: string]
  navigatePreset: [page: string, preset: NavPreset]
  completed: []
  receipt: [result: QuarkReceiptModel]
  retried: [jobId: number]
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
    :confirm-count="quarkConfirmCount"
    :preset-org-id="quarkPreset?.orgId"
    :preset-filters="quarkPreset?.filters"
    :preset-token="quarkPreset?.token || 0"
    @receipt="emit('receipt', $event)"
    @navigate="(target, preset) => emit('navigatePreset', target, preset)"
    @loaded="emit('loaded')"
  />

  <QuarkBatchesView
    v-if="page === 'quark-batches'"
    :key="me.id"
    ref="childView"
    :global="global"
    :confirmation-id="quarkConfirmationId"
    @retried="emit('retried', $event)"
    @navigate="(target, preset) => emit('navigatePreset', target, preset)"
    @loaded="emit('loaded')"
  />
</template>
