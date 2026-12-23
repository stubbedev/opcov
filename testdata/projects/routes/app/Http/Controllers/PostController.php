<?php

namespace App\Http\Controllers;

final class PostController extends BaseController
{
    public function show(): string
    {
        return 'post';
    }

    public function update(): string
    {
        $this->audit->record('update');

        return 'updated';
    }
}
