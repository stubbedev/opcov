<?php

use App\Models\Report;
use App\Support\Formatter;

?>
<?php use \App\Models\Chart; ?>
<div>
    
    <?php if (isset($__livewire)) echo $__livewire->renderIslandDirective(name: 'revenue', lazy: true, token: 'dd0829bd-1'); ?>
    <?php if(\Livewire\Mechanisms\ExtendBlade\ExtendBlade::isRenderingLivewireComponent()): ?><!--[if BLOCK]><![endif]--><?php endif; ?><?php if($after): ?>
        after
    <?php endif; ?><?php if(\Livewire\Mechanisms\ExtendBlade\ExtendBlade::isRenderingLivewireComponent()): ?><!--[if ENDBLOCK]><![endif]--><?php endif; ?>
</div>
