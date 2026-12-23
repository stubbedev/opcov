<?php $__env->startSection('title', 'Page Title'); ?>
<?php $__env->startSection('sidebar'); ?>
    <?php echo \Illuminate\View\Factory::parentPlaceholder('sidebar'); ?>
    <p>Appended</p>
<?php echo $__env->yieldSection(); ?>
<?php $__env->startSection('content'); ?>
    content
<?php $__env->stopSection(); ?>
<?php $__env->startSection('extra'); ?>
    extra
<?php $__env->stopSection(); ?>
<?php $__env->startSection('more'); ?>
    more
<?php $__env->appendSection(); ?>
<?php $__env->startSection('replace'); ?>
    replaced
<?php $__env->stopSection(true); ?>
<?php echo $__env->yieldContent('footer', 'Default footer'); ?>
<?php $__env->startPush('scripts'); ?>
    <script src="/a.js"></script>
<?php $__env->stopPush(); ?>
<?php $__env->startPrepend('scripts'); ?>
    <script src="/b.js"></script>
<?php $__env->stopPrepend(); ?>
<?php if (! $__env->hasRenderedOnce('theme')): $__env->markAsRenderedOnce('theme');
$__env->startPush('styles'); ?>
    <link href="/theme.css">
<?php $__env->stopPush(); endif; ?>
<?php if (! $__env->hasRenderedOnce('reset')): $__env->markAsRenderedOnce('reset');
$__env->startPrepend('styles'); ?>
    <link href="/reset.css">
<?php $__env->stopPrepend(); endif; ?>
<?php echo $__env->yieldPushContent('scripts'); ?>
<?php $__env->startFragment('user-list'); ?>
    list
<?php echo $__env->stopFragment(); ?>


<?php echo $__env->first(['custom.layout', 'layouts.app'], array_diff_key(get_defined_vars(), ['__data' => 1, '__path' => 1]))->render(); ?>
<?php echo $__env->make('layouts.app', array_diff_key(get_defined_vars(), ['__data' => 1, '__path' => 1]))->render(); ?>