export const GRADIENTS = [
  'from-indigo-500 via-purple-500 to-pink-500',
  'from-emerald-500 via-teal-500 to-cyan-500',
  'from-orange-500 via-amber-500 to-yellow-500',
  'from-rose-500 via-red-500 to-orange-500',
  'from-blue-500 via-indigo-500 to-violet-500',
  'from-teal-500 via-cyan-500 to-blue-500',
]

export function getGradientColor(index: number): string {
  return GRADIENTS[index % GRADIENTS.length]
}

export function getGradientColorByName(name: string): string {
  return GRADIENTS[name.length % GRADIENTS.length]
}
