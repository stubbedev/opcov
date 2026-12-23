<p><?php echo ($post->publishedAt())->format('m/d/Y H:i'); ?></p>
<?php if (\Illuminate\Support\Facades\Blade::check('admin')): ?>
    admin only
<?php elseif (\Illuminate\Support\Facades\Blade::check('admin', $other)): ?>
    other
<?php endif; ?>
<?php if (! \Illuminate\Support\Facades\Blade::check('admin')): ?>
    not admin
<?php endif; ?>
<?php $__env->startComponent('components.panel', ['title' => $title]); ?>
    boxed
<?php echo $__env->renderComponent(); ?>
<?php echo $__env->make('partials.card', ['title' => $card->title()], array_diff_key(get_defined_vars(), ['__data' => 1, '__path' => 1]))->render(); ?>
<?php echo $__env->make('partials.card', [], array_diff_key(get_defined_vars(), ['__data' => 1, '__path' => 1]))->render(); ?>
@unknownDirective($foo)
<button @click="open = !open">Toggle</button>
<style>@media (max-width: 600px) { .a { color: red; } }</style>
<?php
?>
