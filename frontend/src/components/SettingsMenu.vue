<script setup lang="ts">
import { useRoute, useRouter } from 'vue-router'
import { LogIn, LogOut, Palette, Settings } from 'lucide-vue-next'
import { ThemeQuickPicker } from '@madsholme/ui/shell'
import { themeIcons, withThemeIcons, useThemeState } from '@madsholme/ui/theme'
import { Button } from '@madsholme/ui/button'
import { themeController } from '../theme'
import { openDialog, signOut, state } from '../dashboard'
import { webuiV2 } from '../webui'
import { appShellThemeOptions, themes, type ThemePreference } from '@madsholme/themes'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuCheckboxItem,
  DropdownMenuTrigger,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubTrigger,
  DropdownMenuSubContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
} from '@madsholme/ui/dropdown-menu'

const router = useRouter()
const route = useRoute()
const compact = defineModel<boolean>({ required: true })
const theme = useThemeState(themeController)
const quickChoices = [
  { value: 'system' as const, label: 'System', icon: themeIcons.system },
  ...withThemeIcons(appShellThemeOptions),
]
</script>
<template>
  <DropdownMenu :modal="false"
    ><DropdownMenuTrigger as-child
      ><Button
        variant="ghost"
        :size="webuiV2 ? 'default' : 'icon'" class="settings-trigger"
        aria-label="Settings"
        data-site-header-interactive
        ><Settings :size="18" /><span v-if="webuiV2">Settings</span></Button></DropdownMenuTrigger
    ><DropdownMenuContent align="end" class="settings-menu"
      ><DropdownMenuLabel>{{
        state.session.signed_in ? 'Signed in to this host' : 'Read-only access'
      }}</DropdownMenuLabel>
      <p v-if="!state.session.password_set" class="menu-help">
        Run <code>devkit web password</code> on the host to enable actions.
      </p>
      <DropdownMenuItem @select="router.push('/settings/secrets')">Secrets</DropdownMenuItem>
      <DropdownMenuItem v-if="!webuiV2" as-child>
        <a :href="`/?ui=v2#${route.fullPath}`" target="_blank" rel="noopener">Open WebUI v2</a>
      </DropdownMenuItem>
      <DropdownMenuSeparator />
      <DropdownMenuCheckboxItem v-model="compact">Compact layout</DropdownMenuCheckboxItem>
      <ThemeQuickPicker v-if="webuiV2" :choices="quickChoices"
        :preference="theme.preference.value" :error="theme.saveError.value"
        @select="theme.select" />
      <DropdownMenuSub
        ><DropdownMenuSubTrigger><Palette :size="16" />{{ webuiV2 ? "All themes" : "Theme" }}</DropdownMenuSubTrigger
        ><DropdownMenuSubContent class="theme-menu"
          ><DropdownMenuRadioGroup
            :model-value="theme.preference.value"
            @update:model-value="theme.select($event as ThemePreference)"
            ><DropdownMenuRadioItem value="system">Match system</DropdownMenuRadioItem
            ><DropdownMenuRadioItem
              v-for="choice in themes"
              :key="choice.key"
              :value="choice.key"
              >{{ choice.label }}</DropdownMenuRadioItem
            ></DropdownMenuRadioGroup
          ></DropdownMenuSubContent
        ></DropdownMenuSub
      ><DropdownMenuItem
        v-if="state.session.signed_in"
        :disabled="state.pending"
        @select="signOut"
        ><LogOut :size="16" />Sign out</DropdownMenuItem
      ><DropdownMenuItem
        v-else-if="state.session.password_set"
        @select="openDialog('signin')"
        ><LogIn :size="16" />Sign in</DropdownMenuItem
      ></DropdownMenuContent
    ></DropdownMenu
  >
</template>
