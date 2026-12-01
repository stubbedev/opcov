<?php

namespace App\Http\Controllers;

use App\Data\UserData;
use Illuminate\Routing\Controller;

class UserController extends Controller
{
    public function store(UserData $data)
    {
        return $data;
    }
}
