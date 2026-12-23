import type { DerivedSpec, Engine } from '@/api/generated';
import { formatMemory } from '@/lib/format';

const millisPerCpu = 1000;

/** Returns what a new instance amounts to, for the summary next to the form. */
export function summaryItems(
  engine: Engine,
  derived: DerivedSpec,
): { label: string; value: string }[] {
  const { totalPods, proxyPods, cpuMillis, memoryMb, maxMemoryMb } = derived;
  const { storageGbPerPod, tieringStorageGbPerPod } = derived;
  const dataPods = totalPods - proxyPods;
  const storage = (storageGbPerPod ?? 0) + (tieringStorageGbPerPod ?? 0);
  const items = [
    {
      label: 'Pods',
      value: proxyPods === 0 ? `${dataPods}` : `${dataPods}, and ${proxyPods} for the proxy`,
    },
    { label: 'CPU per pod', value: formatCpu(cpuMillis) },
    { label: 'Memory per pod', value: formatMemory(memoryMb) },
  ];
  if (engine === 'redis') {
    items.push({ label: 'maxmemory', value: formatMemory(maxMemoryMb) });
  }
  items.push({
    label: 'Storage per pod',
    value: storageGbPerPod === null ? 'None' : `${storageGbPerPod} GiB`,
  });
  if (tieringStorageGbPerPod !== null) {
    items.push({ label: 'Tiering per pod', value: `${tieringStorageGbPerPod} GiB` });
  }
  items.push({
    label: 'In total',
    value: [
      formatCpu(cpuMillis * dataPods),
      `${formatMemory(memoryMb * dataPods)} of memory`,
      ...(storage === 0 ? [] : [`${storage * dataPods} GiB of storage`]),
    ].join(', '),
  });
  return items;
}

function formatCpu(millis: number): string {
  const cores = millis / millisPerCpu;
  return cores === 1 ? '1 core' : `${cores} cores`;
}
