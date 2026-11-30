<div>
    <button wire:click="increment">+</button>
    <button wire:click.prevent="save(item.id, 'draft')">Save</button>
    <form wire:submit="submitForm">
        <input wire:model.live="form.email">
        <span wire:loading wire:target="save, submitForm">Saving</span>
    </form>
    <div wire:poll.5s="refreshStats" wire:init="loadData"></div>
    <div wire:show="isOpen" wire:text="$parent.count"></div>
    <button wire:click="$set('tab', 'settings')">Tab</button>
    <button wire:click="$refresh">Refresh</button>
    <div x-data="{ value: <?php if ((object) ('value') instanceof \Livewire\WireDirective) : ?>window.Livewire.find('<?php echo e($__livewire->getId()); ?>').entangle('<?php echo e('value'->value()); ?>')<?php echo e('value'->hasModifier('live') ? '.live' : ''); ?><?php else : ?>window.Livewire.find('<?php echo e($__livewire->getId()); ?>').entangle('<?php echo e('value'); ?>')<?php endif; ?> }"></div>
    <div x-init="window.Livewire.find('<?php echo e($_instance->getId()); ?>').call('ping')"></div>
    <?php app("livewire")->forceAssetInjection(); ?><div x-persist="<?php echo e('player'); ?>">
        <audio src="/song.mp3"></audio>
    </div>
    <template x-teleport="<?php echo e('body'); ?>">
        <div>modal</div>
    </template>
        <?php
        $__scriptKey = '0-0';
        ob_start();
    ?>
    <script>$wire.on('saved', () => alert('saved'))</script>
        <?php
        $__output = ob_get_clean();

        \Livewire\store($this)->push('scripts', $__output, $__scriptKey)
    ?>
        <?php
        $__assetKey = '0-1';

        ob_start();
    ?>
    <script src="/chart.js"></script>
        <?php
        $__output = ob_get_clean();

        // If the asset has already been loaded anywhere during this request, skip it...
        if (in_array($__assetKey, \Livewire\Features\SupportScriptsAndAssets\SupportScriptsAndAssets::$alreadyRunAssetKeys)) {
            // Skip it...
        } else {
            \Livewire\Features\SupportScriptsAndAssets\SupportScriptsAndAssets::$alreadyRunAssetKeys[] = $__assetKey;

            // Check if we're in a Livewire component or not and store the asset accordingly...
            if (isset($this)) {
                \Livewire\store($this)->push('assets', $__output, $__assetKey);
            } else {
                \Livewire\Features\SupportScriptsAndAssets\SupportScriptsAndAssets::$nonLivewireAssets[$__assetKey] = $__output;
            }
        }
    ?>
</div>
