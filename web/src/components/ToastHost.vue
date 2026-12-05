<script setup>
import { toastState } from '../utils/toast'
</script>

<template>
  <Teleport to="body">
    <Transition name="fade">
      <div
        v-if="toastState.visible"
        class="pointer-events-none fixed inset-x-0 bottom-24 z-[80] flex justify-center px-6"
      >
        <div class="max-w-[90%] rounded-xl bg-inverse/92 px-4 py-2.5 text-center text-base text-on-inverse shadow-float">
          {{ toastState.text }}
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
