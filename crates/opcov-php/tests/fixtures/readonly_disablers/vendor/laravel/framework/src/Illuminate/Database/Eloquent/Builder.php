<?php

namespace Illuminate\Database\Eloquent;

class Builder
{
    protected $model;

    public function __construct(protected $query)
    {
    }

    public function setModel(Model $model)
    {
        $this->model = $model;

        return $this;
    }

    public function newModelInstance($attributes = [])
    {
        return $this->model->newInstance($attributes);
    }

    public function hydrate(array $items)
    {
        $instance = $this->newModelInstance();

        return array_map(function ($item) use ($instance) {
            return $instance->newFromBuilder($item);
        }, $items);
    }
}
