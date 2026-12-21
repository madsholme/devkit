<script setup lang="ts">
import { Server, ExternalLink, QrCode } from 'lucide-vue-next'
import { Tooltip, TooltipContent, TooltipTrigger } from '@madsholme/ui/tooltip'
import { Button } from '@madsholme/ui/button'
import { Badge } from '@madsholme/ui/badge'
import { state, pairDevice } from '../dashboard'
import { safeURL } from '../format'
</script>
<template>
  <div class="host-line">
    <div class="host-identity">
      <Server :size="16" /><strong>{{ state.overview?.host.name || 'devkit host' }}</strong
      ><span class="muted">{{ state.overview?.host.domain }}</span>
    </div>
    <div class="host-services">
      <template v-for="service in state.overview?.host.services || []" :key="service.name"
        ><Tooltip
          ><TooltipTrigger as-child
            ><a
              v-if="safeURL(service.url)"
              :href="safeURL(service.url)"
              target="_blank"
              rel="noopener"
              class="service-link"
              ><span
                class="status-dot"
                :class="service.status === 'up' ? 'is-up' : 'is-down'" />{{ service.name
              }}<ExternalLink :size="12" /></a
            ><span v-else tabindex="0" class="service-link"
              ><span
                class="status-dot"
                :class="service.status === 'up' ? 'is-up' : 'is-down'"
              />{{ service.name }}</span
            ></TooltipTrigger
          ><TooltipContent
            ><p>{{ service.name }} · {{ service.status }}</p>
            <p>{{ service.detail }}</p>
            <p v-if="service.name === 'Traefik'">
              Certificate: {{ state.overview?.host.certificate_expires }}
            </p></TooltipContent
          ></Tooltip
        ><Badge
          v-if="service.name === 'Traefik' && (state.overview!.host.certificate_days == null || state.overview!.host.certificate_days < 21)"
          variant="warning"
          >Certificate
          {{
            state.overview!.host.certificate_days == null
              ? 'unavailable'
              : state.overview!.host.certificate_days < 0
              ? 'expired'
              : `expires in ${state.overview!.host.certificate_days}d`
          }}</Badge
        ></template
      ><Button
        v-if="
          state.session.signed_in &&
          state.session.pair &&
          state.overview?.host.services.some((s) => s.name === 'T3 Code' && s.status === 'up')
        "
        variant="ghost"
        size="sm"
        @click="pairDevice"
        ><QrCode :size="15" />Pair device</Button
      >
    </div>
  </div>
</template>
