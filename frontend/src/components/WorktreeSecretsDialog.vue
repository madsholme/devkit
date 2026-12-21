<script setup lang="ts">
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from '@madsholme/ui/dialog'
import { state } from '../dashboard'
import type { Checkout } from '../types'
import ProjectSecrets from './ProjectSecrets.vue'

defineProps<{ title: string; name?: string; checkout?: Checkout }>()
defineEmits<{ close: [] }>()
</script>

<template>
  <Dialog :open="Boolean(checkout && state.session.signed_in)" @update:open="!$event && $emit('close')">
    <DialogContent class="worktree-secrets-dialog">
      <DialogHeader>
        <DialogTitle>{{ title }}</DialogTitle>
        <DialogDescription>{{ name }} · Values stay hidden until you reveal or copy them.</DialogDescription>
      </DialogHeader>
      <ProjectSecrets v-if="checkout && state.session.signed_in" :key="checkout.path"
        :root="checkout.path" :checkouts="[checkout]" default-scope="worktree" quick-access />
    </DialogContent>
  </Dialog>
</template>

<style scoped>
:global(.worktree-secrets-dialog) {
  width: calc(100vw - 2rem);
  max-width: 72rem;
  max-height: calc(100dvh - 2rem);
  overflow-y: auto;
}
:global(.worktree-secrets-dialog [data-slot="dialog-description"]) { overflow-wrap: anywhere; }
</style>
