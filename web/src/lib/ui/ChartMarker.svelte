<script lang="ts">
	import type { Shape } from '#lib/benchmark-compare.ts';
	let {
		x,
		y,
		shape = 'circle',
		color,
		r = 5,
		hollow = false
	}: {
		x: number;
		y: number;
		shape?: Shape;
		color: string;
		r?: number;
		hollow?: boolean;
	} = $props();
	const fill = $derived(hollow ? 'var(--color-surface, #fff)' : color);
	const points = $derived(
		shape === 'diamond'
			? `${x},${y - r * 1.25} ${x + r * 1.25},${y} ${x},${y + r * 1.25} ${x - r * 1.25},${y}`
			: `${x},${y - r * 1.2} ${x + r * 1.1},${y + r * 0.9} ${x - r * 1.1},${y + r * 0.9}`
	);
	const polygon = $derived.by(() => {
		if (shape === 'plus' || shape === 'cross') {
			const arms = [
				[-1, -0.3],
				[-0.3, -0.3],
				[-0.3, -1],
				[0.3, -1],
				[0.3, -0.3],
				[1, -0.3],
				[1, 0.3],
				[0.3, 0.3],
				[0.3, 1],
				[-0.3, 1],
				[-0.3, 0.3],
				[-1, 0.3]
			];
			return arms
				.map(([dx, dy]) =>
					shape === 'cross'
						? `${x + (dx - dy) * r * 0.8},${y + (dx + dy) * r * 0.8}`
						: `${x + dx * r},${y + dy * r}`
				)
				.join(' ');
		}
		const vertices = { 'triangle-down': 3, pentagon: 5, hexagon: 6, star: 10 };
		if (
			shape !== 'triangle-down' &&
			shape !== 'pentagon' &&
			shape !== 'hexagon' &&
			shape !== 'star'
		)
			return '';
		return Array.from({ length: vertices[shape] }, (_, i) => {
			const angle =
				(2 * Math.PI * i) / vertices[shape] +
				(shape === 'triangle-down' ? Math.PI / 2 : -Math.PI / 2);
			const radius = r * (shape === 'star' && i % 2 ? 0.5 : 1.15);
			return `${x + Math.cos(angle) * radius},${y + Math.sin(angle) * radius}`;
		}).join(' ');
	});
</script>

{#if shape === 'square'}
	<rect
		x={x - r * 0.9}
		y={y - r * 0.9}
		width={r * 1.8}
		height={r * 1.8}
		{fill}
		stroke={color}
		stroke-width="2"
	/>
{:else if shape === 'diamond' || shape === 'triangle'}
	<polygon {points} {fill} stroke={color} stroke-width="2" />
{:else if polygon}
	<polygon points={polygon} {fill} stroke={color} stroke-width="1.5" />
{:else}
	<circle cx={x} cy={y} {r} {fill} stroke={color} stroke-width="2" />
{/if}
