<script setup lang="ts">
import { computed } from "vue";
import { useRouter } from "vue-router";
import type { LocationQueryRaw } from "vue-router";
import { profileTarget, type ProfileKind } from "@/utils/profileTarget";

defineOptions({ name: "ProfileLink" });

const props = defineProps<{
  kind: ProfileKind;
  objectKey?: string | number | null;
  query?: LocationQueryRaw;
}>();

const router = useRouter();
const href = computed(() => {
  const key = props.objectKey;
  if (key === undefined || key === null || key === "") return "";
  return router.resolve(profileTarget(props.kind, key, props.query ?? {})).href;
});
</script>

<template>
  <a
    v-if="href"
    :href="href"
    target="_blank"
    rel="noopener noreferrer"
    class="profile-link"
    @click.stop
  ><slot /></a>
  <span v-else class="profile-link is-empty"><slot /></span>
</template>
