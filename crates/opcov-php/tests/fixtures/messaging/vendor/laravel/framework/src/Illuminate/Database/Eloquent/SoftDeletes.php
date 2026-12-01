<?php

namespace Illuminate\Database\Eloquent;

trait SoftDeletes
{
    public function forceDelete()
    {
        return true;
    }
}
