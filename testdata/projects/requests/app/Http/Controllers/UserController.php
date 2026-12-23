<?php

namespace App\Http\Controllers;

use App\Http\Requests\StoreUser;
use App\Http\Requests\UpdateUser;
use App\Http\Responses\Download;
use App\Validation\Checked;

class UserController extends Controller
{
    public function store(StoreUser $request, Checked $checked)
    {
        return $request->normalize();
    }

    public function update(?UpdateUser $request): Download
    {
        return new Download();
    }

    private function helper(StoreUser $request): Download
    {
        return new Download();
    }

    public function __construct(UpdateUser $request)
    {
    }
}
