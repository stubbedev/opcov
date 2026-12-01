<?php

namespace App\Http\Controllers\Tables;

use App\Http\Resources\UserResource;
use Illuminate\Contracts\Routing\ResponseFactory;
use Illuminate\Http\Resources\Json\ResourceCollection;

class TableController
{
    public function __construct(private ResponseFactory $responses)
    {
    }

    public function users(array $users)
    {
        return $this->responses->tableFrontend(UserResource::collection($users), ['name'], 200);
    }

    public function collected(ResourceCollection $collection)
    {
        return $this->responses->tableFrontend($collection, ['name'], 200);
    }

    public function loose($anything)
    {
        return $this->responses->tableLoose($anything, 200);
    }

    public function unwrapped(array $users)
    {
        return $this->responses->tableUnwrapped(UserResource::collection($users), 200);
    }
}
