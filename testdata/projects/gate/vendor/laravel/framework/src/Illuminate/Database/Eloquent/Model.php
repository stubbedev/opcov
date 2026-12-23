<?php

namespace Illuminate\Database\Eloquent;

abstract class Model
{
    public function save(array $options = [])
    {
        return true;
    }

    public function update(array $attributes = [], array $options = [])
    {
        return true;
    }

    public function delete()
    {
        return true;
    }

    public function restore()
    {
        return true;
    }

    public static function create(array $attributes = [])
    {
        return new static;
    }
}
