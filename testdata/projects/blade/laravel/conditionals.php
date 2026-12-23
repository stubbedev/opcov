<?php if($user->isAdmin()): ?>
    admin
<?php elseif($user->isEditor()): ?>
    editor
<?php else: ?>
    guest
<?php endif; ?>
<?php if($upper): ?>
upper
<?php endif; ?>
<?php if (! ($user->banned())): ?>
    allowed
<?php endif; ?>
<?php if(isset($records)): ?>
    <?php echo e(count($records)); ?>

<?php endif; ?>
<?php if(empty($records)): ?>
    none
<?php endif; ?>
<?php if(auth()->guard()->check()): ?>
    authed
<?php elseif(auth()->guard('admin')->check()): ?>
    admin guard
<?php endif; ?>
<?php if(auth()->guard('api')->guest()): ?>
    api guest
<?php endif; ?>
<?php if(app()->environment(['local', 'staging'])): ?>
    local
<?php endif; ?>
<?php if(app()->environment('production')): ?>
    prod
<?php endif; ?>
<?php if (! empty(trim($__env->yieldContent('sidebar')))): ?>
    <div><?php echo $__env->yieldContent('sidebar'); ?></div>
<?php endif; ?>
<?php if (empty(trim($__env->yieldContent('nav')))): ?>
    no nav
<?php endif; ?>
<?php if (! $__env->isStackEmpty('scripts')): ?>
    has scripts
<?php endif; ?>
<?php switch($type):
    case (1): ?>
        one
        <?php break; ?>
    <?php case (2): ?>
        two
        <?php break; ?>
    <?php default: ?>
        other
<?php endswitch; ?>
<?php if (! $__env->hasRenderedOnce('assets')): $__env->markAsRenderedOnce('assets'); ?>
    once
<?php endif; ?>
<input type="checkbox" <?php if($active): echo 'checked'; endif; ?> <?php if($locked): echo 'disabled'; endif; ?> <?php if($must): echo 'required'; endif; ?> <?php if($ro): echo 'readonly'; endif; ?> <?php if($sel): echo 'selected'; endif; ?>>
<?php if($condition): $__env->startPush( 'scripts'); ?>
    pushed
<?php $__env->stopPush(); elseif($other): $__env->startPush( 'styles'); ?>
    other
<?php $__env->stopPush(); else: $__env->startPush('footer'); ?>
    footer
<?php $__env->stopPush(); endif; ?>
<?php echo (($flag) ? 'true' : 'false'); ?>
<?php if (app(\Illuminate\Contracts\Auth\Access\Gate::class)->check('update', $post)): ?>
    can update
<?php elseif (app(\Illuminate\Contracts\Auth\Access\Gate::class)->check('view', $post)): ?>
    can view
<?php endif; ?>
<?php if (app(\Illuminate\Contracts\Auth\Access\Gate::class)->denies('delete', $post)): ?>
    cannot delete
<?php elseif (app(\Illuminate\Contracts\Auth\Access\Gate::class)->denies('archive', $post)): ?>
    cannot archive
<?php endif; ?>
<?php if (app(\Illuminate\Contracts\Auth\Access\Gate::class)->any(['edit', 'publish'], $post)): ?>
    any
<?php elseif (app(\Illuminate\Contracts\Auth\Access\Gate::class)->any(['read'], $post)): ?>
    read
<?php endif; ?>
<?php $__sessionArgs = ['status'];
if (session()->has($__sessionArgs[0])) :
if (isset($value)) { $__sessionPrevious[] = $value; }
$value = session()->get($__sessionArgs[0]); ?>
    <?php echo e($value); ?>

<?php unset($value);
if (isset($__sessionPrevious) && !empty($__sessionPrevious)) { $value = array_pop($__sessionPrevious); }
if (isset($__sessionPrevious) && empty($__sessionPrevious)) { unset($__sessionPrevious); }
endif;
unset($__sessionArgs); ?>
<?php $__contextArgs = ['tenant'];
if (context()->has($__contextArgs[0])) :
if (isset($value)) { $__contextPrevious[] = $value; }
$value = context()->get($__contextArgs[0]); ?>
    <?php echo e($value); ?>

<?php unset($value);
if (isset($__contextPrevious) && !empty($__contextPrevious)) { $value = array_pop($__contextPrevious); }
if (isset($__contextPrevious) && empty($__contextPrevious)) { unset($__contextPrevious); }
endif;
unset($__contextArgs); ?>
<?php $__errorArgs = ['email', 'login'];
$__bag = $errors->getBag($__errorArgs[1] ?? 'default');
if ($__bag->has($__errorArgs[0])) :
if (isset($message)) { $__messageOriginal = $message; }
$message = $__bag->first($__errorArgs[0]); ?>
    <?php echo e($message); ?>

<?php unset($message);
if (isset($__messageOriginal)) { $message = $__messageOriginal; }
endif;
unset($__errorArgs, $__bag); ?>
