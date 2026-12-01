<?php

namespace Illuminate\Database\Eloquent;

interface Scope
{
    /**
     * @param  \Illuminate\Database\Eloquent\Builder<*>  $builder
     * @return void
     */
    public function apply(Builder $builder, Model $model);
}
