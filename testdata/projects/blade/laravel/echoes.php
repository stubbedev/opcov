<h1><?php echo e($title); ?></h1>
<p><?php echo $body; ?></p>
<p><?php echo e($legacy); ?></p>
<p>{{ $client }}</p>
<p>{!! $clientRaw !!}</p>

<?php echo e($user->name()); ?>

<?php echo e($user->profile()->avatar()); ?>

<?php echo e($multi
        ->line()); ?>

<span><?php echo e($a); ?></span><?php echo e($b); ?>

Text with email@example.com and <?php echo e($c ?? 'default'); ?>

<?php echo json_encode(['a' => 1]); ?>

